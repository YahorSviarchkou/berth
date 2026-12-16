package compose

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

// helperEnv names what TestHelperProcess does when the test binary runs
// as the stand-in for docker.
const helperEnv = "BERTH_COMPOSE_HELPER"

// TestHelperProcess is not a test: helperCLI runs the test binary in its
// place, and it acts as docker would.
func TestHelperProcess(t *testing.T) {
	mode := os.Getenv(helperEnv)
	if mode == "" {
		return
	}
	switch mode {
	case "lines":
		// stdout and stderr in turn, to check they share one ordered pipe.
		for i := 1; i <= 200; i++ {
			if i%2 == 0 {
				fmt.Fprintf(os.Stderr, "err %d\n", i)
			} else {
				fmt.Fprintf(os.Stdout, "out %d\n", i)
			}
		}
	case "fail":
		fmt.Fprintln(os.Stdout, "Container shop-auth-1 Creating")
		fmt.Fprintln(os.Stderr, "boom")
		os.Exit(3)
	case "sleep":
		fmt.Println("ready")
		time.Sleep(30 * time.Second)
	case "stubborn":
		signal.Ignore(os.Interrupt)
		fmt.Println("ready")
		time.Sleep(30 * time.Second)
	case "orphan":
		// A child that keeps stdout open after this process exits, as the
		// compose plugin can after the docker CLI is gone.
		cmd := exec.Command(os.Args[0], os.Args[1:]...)
		cmd.Env = append(os.Environ(), helperEnv+"=silent")
		cmd.Stdout = os.Stdout
		if err := cmd.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("child %d\n", cmd.Process.Pid)
	case "stdin":
		// Echoes stdin, as compose reads a spec given as --file=-.
		data, _ := io.ReadAll(os.Stdin)
		fmt.Print(string(data))
	case "silent":
		time.Sleep(5 * time.Second)
	}
	os.Exit(0)
}

func helperCLI(t *testing.T, mode string) *CLI {
	t.Helper()
	t.Setenv(helperEnv, mode)
	c := NewCLI("")
	c.exe = []string{os.Args[0], "-test.run=^TestHelperProcess$", "--"}
	c.grace = time.Second
	return c
}

// stream runs the helper and fails the test if a line arrives after
// runStream has returned.
func stream(t *testing.T, ctx context.Context, c *CLI, onLine func(string)) (time.Duration, error) {
	t.Helper()
	var returned atomic.Bool
	start := time.Now()
	err := c.runStream(ctx, "", nil, func(l string) {
		if returned.Load() {
			t.Errorf("line %q after runStream returned", l)
		}
		onLine(l)
	})
	returned.Store(true)
	return time.Since(start), err
}

func TestRunStreamOrder(t *testing.T) {
	c := helperCLI(t, "lines")
	var got []string
	_, err := stream(t, context.Background(), c, func(l string) { got = append(got, l) })
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for i := 1; i <= 200; i++ {
		if i%2 == 0 {
			want = append(want, fmt.Sprintf("err %d", i))
		} else {
			want = append(want, fmt.Sprintf("out %d", i))
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %d lines, first %q; want stdout and stderr in turn", len(got), got[:min(4, len(got))])
	}
}

func TestRunStreamFailure(t *testing.T) {
	c := helperCLI(t, "fail")
	var got []string
	_, err := stream(t, context.Background(), c, func(l string) { got = append(got, l) })
	if err == nil {
		t.Fatal("exit 3 returned no error")
	}
	if !reflect.DeepEqual(got, []string{"Container shop-auth-1 Creating", "boom"}) {
		t.Errorf("lines = %q", got)
	}
}

func TestRunStreamCancel(t *testing.T) {
	for _, mode := range []string{"sleep", "stubborn"} {
		t.Run(mode, func(t *testing.T) {
			c := helperCLI(t, mode)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ready := make(chan struct{})
			var once atomic.Bool
			go func() {
				<-ready
				cancel()
			}()
			took, err := stream(t, ctx, c, func(l string) {
				if l == "ready" && once.CompareAndSwap(false, true) {
					close(ready)
				}
			})
			if err == nil {
				t.Error("a cancelled command returned no error")
			}
			// An interrupt ends "sleep" at once; "stubborn" ignores it and
			// is killed after the grace period. Where interrupts do not
			// exist, both are killed at once.
			if took > c.grace+5*time.Second {
				t.Errorf("cancel took %v, grace is %v", took, c.grace)
			}
		})
	}
}

func TestRunStreamOrphanKeepsPipe(t *testing.T) {
	c := helperCLI(t, "orphan")
	var got []string
	took, err := stream(t, context.Background(), c, func(l string) { got = append(got, l) })
	if err != nil {
		t.Errorf("a command that exited 0 failed: %v", err)
	}
	if took > c.grace+3*time.Second {
		t.Errorf("runStream waited %v for the child, grace is %v", took, c.grace)
	}
	// The child would outlive the test and lock the test binary.
	var pid int
	if len(got) != 1 {
		t.Fatalf("lines = %q", got)
	}
	if _, err := fmt.Sscanf(got[0], "child %d", &pid); err != nil {
		t.Fatalf("lines = %q", got)
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
		_, _ = p.Wait()
	}
}

func TestRunOutput(t *testing.T) {
	c := helperCLI(t, "fail")
	out, err := c.runOutput(context.Background(), "", nil)
	if err == nil || err.Error() != "boom" {
		t.Errorf("runOutput = %q, %v; want the last stderr line", out, err)
	}
	c = helperCLI(t, "lines")
	out, err = c.runOutput(context.Background(), "", nil)
	if err != nil || len(out) == 0 {
		t.Errorf("runOutput = %d bytes, %v", len(out), err)
	}
}

func TestRunStreamIn(t *testing.T) {
	c := helperCLI(t, "stdin")
	var got []string
	if err := c.runStreamIn(context.Background(), "", nil, []byte("name: web\nservices: {}\n"), func(l string) { got = append(got, l) }); err != nil {
		t.Fatal(err)
	}
	if want := []string{"name: web", "services: {}"}; !reflect.DeepEqual(got, want) {
		t.Errorf("stdin came back as %q, want %q", got, want)
	}
}
