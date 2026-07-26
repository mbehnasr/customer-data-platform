package importer

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mbehnasr/customer-data-platform/internal/event"
)

// fakeSender records what the core delivered. It copies each batch because the
// core reuses the underlying slice after a flush.
type fakeSender struct {
	batches    [][]event.Envelope
	identifies []event.Envelope
}

func (f *fakeSender) Batch(_ context.Context, envs []event.Envelope) (int, int, error) {
	f.batches = append(f.batches, append([]event.Envelope(nil), envs...))
	return len(envs), 0, nil
}

func (f *fakeSender) Identify(_ context.Context, env event.Envelope) error {
	f.identifies = append(f.identifies, env)
	return nil
}

func writeNDJSON(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "export.ndjson")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatalf("write input: %v", err)
	}
	return p
}

func TestRun_BatchesTracks(t *testing.T) {
	in := writeNDJSON(
		t,
		`{"type":"track","event":"A","userId":"u1"}`,
		`{"type":"track","event":"B","userId":"u1"}`,
		`{"type":"track","event":"C","userId":"u1"}`,
	)
	fs := &fakeSender{}
	stats, err := Run(context.Background(), Options{Source: SourceSegment, Input: in, BatchSize: 2}, fs, io.Discard)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if stats.Read != 3 || stats.Tracks != 3 || stats.Batches != 2 {
		t.Fatalf("stats = %+v, want read 3 tracks 3 batches 2", stats)
	}
	if len(fs.batches) != 2 || len(fs.batches[0]) != 2 || len(fs.batches[1]) != 1 {
		t.Fatalf("batch shapes wrong: %v", fs.batches)
	}
	if fs.batches[0][0].Name != "A" || fs.batches[1][0].Name != "C" {
		t.Errorf("batch contents/order wrong: %v", fs.batches)
	}
}

func TestRun_RoutesIdentifyAndFlushesTracksFirst(t *testing.T) {
	in := writeNDJSON(
		t,
		`{"type":"track","event":"A","userId":"u1"}`,
		`{"type":"identify","userId":"u1","traits":{"plan":"pro"}}`,
		`{"type":"track","event":"B","userId":"u1"}`,
		`{"type":"identify","anonymousId":"a1","traits":{"x":1}}`, // no user id → skipped
	)
	fs := &fakeSender{}
	stats, err := Run(context.Background(), Options{Source: SourceSegment, Input: in, BatchSize: 100}, fs, io.Discard)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if stats.Tracks != 2 || stats.Identifies != 1 || stats.Skipped != 1 {
		t.Fatalf("stats = %+v, want tracks 2 identifies 1 skipped 1", stats)
	}
	// The pending track (A) must be flushed before the identify.
	if len(fs.batches) != 2 || fs.batches[0][0].Name != "A" || fs.batches[1][0].Name != "B" {
		t.Fatalf("expected A flushed before identify, then B: %v", fs.batches)
	}
	if len(fs.identifies) != 1 || fs.identifies[0].UserID != "u1" || fs.identifies[0].Properties["plan"] != "pro" {
		t.Errorf("identify wrong: %v", fs.identifies)
	}
}

func TestRun_SkipsUnsupportedAndMalformed(t *testing.T) {
	in := writeNDJSON(
		t,
		`{"type":"track","event":"A","userId":"u1"}`,
		`not json`,
		`{"type":"group","userId":"u1"}`,
		`{"type":"track","event":"B","userId":"u1"}`,
	)
	fs := &fakeSender{}
	stats, err := Run(context.Background(), Options{Source: SourceSegment, Input: in}, fs, io.Discard)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if stats.Read != 4 || stats.Skipped != 2 || stats.Tracks != 2 {
		t.Fatalf("stats = %+v, want read 4 skipped 2 tracks 2", stats)
	}
}

func TestRun_WebEngageAutoDetect(t *testing.T) {
	in := writeNDJSON(
		t,
		`{"userId":"u1","eventName":"Order Placed","eventData":{"amt":5}}`,
		`{"userId":"u1","attributes":{"we_email":"e@x.co","plan":"pro"}}`,
	)
	fs := &fakeSender{}
	stats, err := Run(context.Background(), Options{Source: SourceWebEngage, Input: in, BatchSize: 100}, fs, io.Discard)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if stats.Tracks != 1 || stats.Identifies != 1 {
		t.Fatalf("stats = %+v, want tracks 1 identifies 1", stats)
	}
	if fs.batches[0][0].Name != "Order Placed" {
		t.Errorf("event name wrong: %v", fs.batches)
	}
	if fs.identifies[0].Properties["email"] != "e@x.co" {
		t.Errorf("we_email should be stripped to email: %v", fs.identifies[0].Properties)
	}
}

func TestRun_ResumeSkipsCommittedRecords(t *testing.T) {
	in := writeNDJSON(
		t,
		`{"type":"track","event":"A","userId":"u1"}`,
		`{"type":"track","event":"B","userId":"u1"}`,
		`{"type":"track","event":"C","userId":"u1"}`,
	)
	cp := filepath.Join(t.TempDir(), "export.cursor")

	// First run commits all three (batch size 100 → one flush, committed = 3).
	fs1 := &fakeSender{}
	s1, err := Run(context.Background(), Options{Source: SourceSegment, Input: in, BatchSize: 100, Checkpoint: cp}, fs1, io.Discard)
	if err != nil {
		t.Fatalf("run1: %v", err)
	}
	if s1.Tracks != 3 {
		t.Fatalf("run1 tracks = %d, want 3", s1.Tracks)
	}

	// Second run with the same checkpoint resumes: nothing new is read or sent.
	fs2 := &fakeSender{}
	s2, err := Run(context.Background(), Options{Source: SourceSegment, Input: in, BatchSize: 100, Checkpoint: cp}, fs2, io.Discard)
	if err != nil {
		t.Fatalf("run2: %v", err)
	}
	if s2.Read != 0 || s2.Resumed != 3 || s2.Tracks != 0 {
		t.Fatalf("run2 stats = %+v, want read 0 resumed 3 tracks 0", s2)
	}
	if len(fs2.batches) != 0 {
		t.Errorf("resumed run should send nothing, got %v", fs2.batches)
	}
}

func TestRun_CheckpointMismatchIsAnError(t *testing.T) {
	in := writeNDJSON(t, `{"type":"track","event":"A","userId":"u1"}`)
	cp := filepath.Join(t.TempDir(), "export.cursor")
	if err := os.WriteFile(cp, []byte(`{"input":"other.ndjson","source":"segment","committed":5}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Run(context.Background(), Options{Source: SourceSegment, Input: in, Checkpoint: cp}, &fakeSender{}, io.Discard)
	if err == nil {
		t.Fatal("expected an error when the checkpoint is for a different input")
	}
}

func TestRun_DryRunSendsNothingAndWritesNoCheckpoint(t *testing.T) {
	in := writeNDJSON(
		t,
		`{"type":"track","event":"A","userId":"u1"}`,
		`{"type":"identify","userId":"u1","traits":{"plan":"pro"}}`,
	)
	cp := filepath.Join(t.TempDir(), "export.cursor")
	stats, err := Run(context.Background(), Options{Source: SourceSegment, Input: in, Checkpoint: cp, DryRun: true}, nil, io.Discard)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if stats.Tracks != 1 || stats.Identifies != 1 {
		t.Fatalf("dry run stats = %+v, want tracks 1 identifies 1", stats)
	}
	if _, err := os.Stat(cp); !os.IsNotExist(err) {
		t.Errorf("dry run must not write a checkpoint, but %s exists", cp)
	}
}
