package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// TestMain doubles as a slow-subprocess helper. When the test binary is
// re-spawned by TestExecute_contextCancelledDuringRun with the
// TOOLS_TEST_SLOW env var set, it sleeps indefinitely so the test can
// cancel the context and observe that Execute returns promptly.
func TestMain(m *testing.M) {
	if os.Getenv("TOOLS_TEST_SLOW") == "1" {
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	if os.Getenv("TOOLS_TEST_FAIL") == "1" {
		fmt.Fprintln(os.Stderr, "something went wrong")
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// TestExecute_cancelledContext verifies that a pre-cancelled context causes
// Execute to return an error immediately rather than attempting to run the tool.
func TestExecute_cancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	tool := Tool{
		Manifest: Manifest{Name: "test", Command: "./nonexistent"},
		Dir:      t.TempDir(),
	}

	_, err := Execute(ctx, tool, json.RawMessage(`{}`), nil)
	if err == nil {
		t.Fatal("expected error for pre-cancelled context, got nil")
	}
}

// TestExecute_toolStderrIncludedInError verifies that when a tool exits
// non-zero its stderr output is captured and included in the returned error.
func TestExecute_toolStderrIncludedInError(t *testing.T) {
	t.Setenv("TOOLS_TEST_FAIL", "1")

	tool := Tool{
		Manifest: Manifest{Name: "test", Command: os.Args[0]},
		Dir:      t.TempDir(),
	}

	_, err := Execute(context.Background(), tool, json.RawMessage(`{}`), nil)
	if err == nil {
		t.Fatal("expected error for failing tool, got nil")
	}
	if !strings.Contains(err.Error(), "something went wrong") {
		t.Fatalf("error %q does not contain expected stderr output", err.Error())
	}
}

// TestExecute_contextCancelledDuringRun verifies that cancelling the context
// while a tool subprocess is running causes Execute to return an error
// promptly — this is the Ctrl+C case.
func TestExecute_contextCancelledDuringRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// TOOLS_TEST_SLOW=1 causes the re-spawned test binary to sleep for 30s,
	// acting as a stand-in for a slow tool. Execute inherits os.Environ() so
	// the subprocess sees the variable automatically.
	t.Setenv("TOOLS_TEST_SLOW", "1")

	tool := Tool{
		Manifest: Manifest{Name: "slow", Command: os.Args[0]},
		Dir:      t.TempDir(),
	}

	// Cancel the context after 200ms while Execute is blocked on the subprocess.
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	_, err := Execute(ctx, tool, json.RawMessage(`{}`), nil)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected error when context is cancelled mid-execution")
	}
	if elapsed > 5*time.Second {
		t.Fatalf("Execute took %v; expected cancellation within 5s", elapsed)
	}
}
