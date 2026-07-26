// Command importer backfills a vendor's historical export (Segment / WebEngage
// NDJSON) into the platform through the ingestion API, reusing the same field
// translation as the live compatibility adapters. It paces throughput and
// checkpoints progress so a re-run resumes instead of re-sending.
//
//	# preview an export without sending anything
//	importer -source segment -input events.ndjson -dry-run
//
//	# backfill against a gateway, 500 events/sec, resumable
//	importer -source webengage -input export.ndjson \
//	  -endpoint https://ingest.yourco.com -key "$CDP_WRITE_KEY" \
//	  -rate 500 -checkpoint export.cursor
//
// See docs/architecture/MIGRATION_COMPAT.md §5 and cmd/importer/README.md.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/mbehnasr/customer-data-platform/internal/importer"
)

func main() { os.Exit(run()) }

func run() int {
	source := flag.String("source", "", "export format: segment | webengage (required)")
	input := flag.String("input", "-", "NDJSON export path, or - for stdin")
	endpoint := flag.String("endpoint", envOr("GATEWAY_URL", "http://localhost:8080"), "ingestion gateway base URL")
	key := flag.String("key", os.Getenv("CDP_WRITE_KEY"), "API key (or CDP_WRITE_KEY)")
	batch := flag.Int("batch", 100, "track events per Batch call")
	rate := flag.Float64("rate", 0, "max events/sec (0 = unlimited)")
	checkpoint := flag.String("checkpoint", "", "progress file for resume (default <input>.cursor for a file input)")
	dryRun := flag.Bool("dry-run", false, "translate and count only; send nothing")
	flag.Parse()

	if *source == "" {
		return usageErr("-source is required (segment | webengage)")
	}
	src := importer.Source(*source)
	if src != importer.SourceSegment && src != importer.SourceWebEngage {
		return usageErr(fmt.Sprintf("unknown -source %q (want segment or webengage)", *source))
	}

	// Default the checkpoint next to a file input so resume is on by default.
	cp := *checkpoint
	if cp == "" && !*dryRun && *input != "" && *input != "-" {
		cp = *input + ".cursor"
	}

	opts := importer.Options{
		Source:     src,
		Input:      *input,
		BatchSize:  *batch,
		RatePerSec: *rate,
		Checkpoint: cp,
		DryRun:     *dryRun,
	}

	var sender importer.Sender
	if !*dryRun {
		if *key == "" {
			return usageErr("-key (or CDP_WRITE_KEY) is required unless -dry-run")
		}
		sender = importer.NewConnectSender(*endpoint, *key, nil)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if _, err := importer.Run(ctx, opts, sender, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "\nimporter: %v\n", err)
		if cp != "" {
			fmt.Fprintf(os.Stderr, "progress saved to %s — re-run the same command to resume.\n", cp)
		}
		return 1
	}
	return 0
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func usageErr(msg string) int {
	fmt.Fprintln(os.Stderr, "importer: "+msg)
	flag.Usage()
	return 2
}
