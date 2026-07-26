// Package importer streams a vendor's historical export (Segment / WebEngage
// NDJSON) into the platform through the ingestion API, reusing the exact
// translation the live compatibility adapters apply (internal/gateway/compat).
// It is the tooling half of migration compatibility: adapters handle *live*
// traffic, the importer brings *history* so segments and funnels are right on
// day one. See docs/architecture/MIGRATION_COMPAT.md §5.
//
// Track events are batched to the Batch RPC; identifies go to the Identify RPC
// (the batch API carries only events). Throughput is paced, and a checkpoint
// file records progress so an interrupted or re-run import resumes rather than
// re-sending — reinforced by per-event idempotency (a Segment messageId or a
// preserved event id dedups track events at the gateway).
package importer

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/mbehnasr/customer-data-platform/internal/event"
	"github.com/mbehnasr/customer-data-platform/internal/gateway/compat"
)

// Source selects which vendor export format a line is translated from.
type Source string

const (
	// SourceSegment is a Segment tracking-API NDJSON export/replay.
	SourceSegment Source = "segment"
	// SourceWebEngage is a WebEngage events/users NDJSON export.
	SourceWebEngage Source = "webengage"
)

// translators maps a source to the compat translator it reuses. One line of the
// export → one envelope (or an error the importer counts as skipped).
var translators = map[Source]func([]byte) (event.Envelope, error){
	SourceSegment:   compat.TranslateSegment,
	SourceWebEngage: compat.TranslateWebEngage,
}

// Sender delivers translated envelopes to the platform. The core deals only in
// envelopes; the Connect transport (sender.go) converts them to proto. Tests
// supply a fake. A nil Sender means dry-run (translate and count, send nothing).
type Sender interface {
	// Batch delivers track events, returning how many the gateway accepted/rejected.
	Batch(ctx context.Context, events []event.Envelope) (accepted, rejected int, err error)
	// Identify delivers a single user identify (upsert of traits).
	Identify(ctx context.Context, env event.Envelope) error
}

// Options configures a run.
type Options struct {
	Source     Source // required
	Input      string // file path, or "" / "-" for stdin
	BatchSize  int    // track events per Batch call (default 100)
	RatePerSec float64
	Checkpoint string // progress file; empty disables resume
	DryRun     bool   // translate + count only; never send
}

// Stats summarises a run.
type Stats struct {
	Read       int // records read this run (excludes lines skipped by resume)
	Tracks     int // track events sent
	Identifies int // identifies sent
	Skipped    int // unsupported/invalid records, or identifies without a user id
	Accepted   int // events the gateway accepted (Batch)
	Rejected   int // events the gateway rejected (Batch)
	Batches    int
	Resumed    int // records skipped because a checkpoint said they were done
	Elapsed    time.Duration
}

// Run reads opts.Input, translates each record with the source's compat
// translator, and streams to sender (nil = dry-run), pacing throughput and
// checkpointing progress. It returns partial Stats alongside any error, so a
// caller can report what landed before a failure (the checkpoint lets a re-run
// resume from there).
func Run(ctx context.Context, opts Options, sender Sender, out io.Writer) (Stats, error) {
	var stats Stats
	start := time.Now()
	defer func() { stats.Elapsed = time.Since(start) }()

	translate, ok := translators[opts.Source]
	if !ok {
		return stats, fmt.Errorf("unknown source %q (want segment or webengage)", opts.Source)
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = 100
	}

	rc, closeIn, err := openInput(opts.Input)
	if err != nil {
		return stats, err
	}
	defer closeIn()

	// Resume: skip records a prior run already committed. Dry-run never resumes
	// or writes a checkpoint.
	committed := 0
	if !opts.DryRun && opts.Checkpoint != "" {
		if committed, err = readCheckpoint(opts.Checkpoint, opts.Input, opts.Source); err != nil {
			return stats, err
		}
	}

	pacer := newPacer(opts.RatePerSec)
	batch := make([]event.Envelope, 0, opts.BatchSize)
	lastLineInBatch := 0

	commit := func(line int) error {
		if opts.DryRun || opts.Checkpoint == "" {
			return nil
		}
		return writeCheckpoint(opts.Checkpoint, opts.Input, opts.Source, line)
	}
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		pacer.wait(len(batch))
		if sender != nil {
			acc, rej, serr := sender.Batch(ctx, batch)
			if serr != nil {
				return fmt.Errorf("batch send: %w", serr)
			}
			stats.Accepted += acc
			stats.Rejected += rej
		}
		stats.Tracks += len(batch)
		stats.Batches++
		batch = batch[:0]
		return commit(lastLineInBatch)
	}

	sc := bufio.NewScanner(rc)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024) // tolerate large records
	line := 0
	for sc.Scan() {
		if err := ctx.Err(); err != nil {
			_ = flush()
			return stats, err
		}
		raw := sc.Bytes()
		line++
		if line <= committed {
			stats.Resumed++
			continue
		}
		if len(trimSpace(raw)) == 0 {
			continue // blank line
		}
		stats.Read++

		env, terr := translate(cloneBytes(raw))
		if terr != nil {
			stats.Skipped++
			continue
		}

		if env.Type == event.TypeIdentify {
			// Flush pending tracks first so ordering and the checkpoint stay
			// monotonic, then send the identify on its own.
			if err := flush(); err != nil {
				return stats, err
			}
			if env.UserID == "" {
				stats.Skipped++ // Identify RPC is user-id keyed; nothing to attach to
				if err := commit(line); err != nil {
					return stats, err
				}
				continue
			}
			pacer.wait(1)
			if sender != nil {
				if err := sender.Identify(ctx, env); err != nil {
					return stats, fmt.Errorf("identify send: %w", err)
				}
			}
			stats.Identifies++
			if err := commit(line); err != nil {
				return stats, err
			}
			continue
		}

		batch = append(batch, env)
		lastLineInBatch = line
		if len(batch) >= opts.BatchSize {
			if err := flush(); err != nil {
				return stats, err
			}
		}
	}
	if err := sc.Err(); err != nil {
		return stats, fmt.Errorf("read input: %w", err)
	}
	if err := flush(); err != nil {
		return stats, err
	}

	report(out, opts, stats)
	return stats, nil
}

func openInput(path string) (io.Reader, func(), error) {
	if path == "" || path == "-" {
		return os.Stdin, func() {}, nil
	}
	f, err := os.Open(path) //nolint:gosec // operator-supplied export path
	if err != nil {
		return nil, nil, fmt.Errorf("open input: %w", err)
	}
	return f, func() { _ = f.Close() }, nil
}

// checkpoint is the small resume file: which record count has been committed for
// a given input + source.
type checkpoint struct {
	Input     string `json:"input"`
	Source    string `json:"source"`
	Committed int    `json:"committed"`
}

func readCheckpoint(path, input string, source Source) (int, error) {
	b, err := os.ReadFile(path) //nolint:gosec // operator-supplied checkpoint path
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read checkpoint: %w", err)
	}
	var cp checkpoint
	if err := json.Unmarshal(b, &cp); err != nil {
		return 0, fmt.Errorf("parse checkpoint %s: %w", path, err)
	}
	if cp.Input != input || cp.Source != string(source) {
		return 0, fmt.Errorf(
			"checkpoint %s is for input=%q source=%q, not input=%q source=%q; "+
				"remove it to start fresh or point at the original export",
			path, cp.Input, cp.Source, input, source,
		)
	}
	return cp.Committed, nil
}

func writeCheckpoint(path, input string, source Source, committed int) error {
	b, _ := json.Marshal(checkpoint{Input: input, Source: string(source), Committed: committed})
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return fmt.Errorf("write checkpoint: %w", err)
	}
	return nil
}

func report(out io.Writer, opts Options, s Stats) {
	if out == nil {
		return
	}
	mode := "sent"
	if opts.DryRun {
		mode = "dry-run (nothing sent)"
	}
	lines := []string{fmt.Sprintf("\nimport %s — source=%s", mode, opts.Source)}
	if s.Resumed > 0 {
		lines = append(lines, fmt.Sprintf("  resumed:    %d records skipped (already committed)", s.Resumed))
	}
	lines = append(
		lines,
		fmt.Sprintf("  read:       %d records", s.Read),
		fmt.Sprintf("  tracks:     %d (in %d batches)", s.Tracks, s.Batches),
		fmt.Sprintf("  identifies: %d", s.Identifies),
		fmt.Sprintf("  skipped:    %d (unsupported/invalid or identify without user id)", s.Skipped),
	)
	if !opts.DryRun {
		lines = append(lines, fmt.Sprintf("  gateway:    %d accepted, %d rejected", s.Accepted, s.Rejected))
	}
	lines = append(lines, fmt.Sprintf("  elapsed:    %s", s.Elapsed.Round(time.Millisecond)))
	_, _ = io.WriteString(out, strings.Join(lines, "\n")+"\n")
}

// cloneBytes copies a scanner slice, whose backing array is reused on the next
// Scan; the translator may retain sub-slices.
func cloneBytes(b []byte) []byte {
	out := make([]byte, len(b))
	copy(out, b)
	return out
}

func trimSpace(b []byte) []byte {
	for len(b) > 0 && (b[0] == ' ' || b[0] == '\t' || b[0] == '\r' || b[0] == '\n') {
		b = b[1:]
	}
	for len(b) > 0 {
		c := b[len(b)-1]
		if c != ' ' && c != '\t' && c != '\r' && c != '\n' {
			break
		}
		b = b[:len(b)-1]
	}
	return b
}
