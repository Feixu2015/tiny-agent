package hooks

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestNewRegistry(t *testing.T) {
	r := NewRegistry()
	if r == nil {
		t.Fatal("NewRegistry returned nil")
	}
	if r.handlers == nil {
		t.Fatal("handlers map not initialized")
	}
}

func TestRegisterAndFire(t *testing.T) {
	r := NewRegistry()
	ctx := context.Background()

	called := false
	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		called = true
		return HookOutput{Allow: true}, nil
	})

	allowed, output, err := r.FirePreToolUse(ctx, "read_file", map[string]any{"path": "foo"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !allowed {
		t.Fatal("expected allow=true")
	}
	if !called {
		t.Fatal("handler not called")
	}
	if output != "" {
		t.Fatalf("expected empty output, got %q", output)
	}
}

func TestPreToolUseBlock(t *testing.T) {
	r := NewRegistry()
	ctx := context.Background()

	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		return HookOutput{Allow: true}, nil
	})
	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		return HookOutput{Allow: false, Reason: "blocked by policy"}, nil
	})

	allowed, output, err := r.FirePreToolUse(ctx, "write_file", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if allowed {
		t.Fatal("expected allow=false (blocked)")
	}
	if output == "" {
		t.Fatal("expected non-empty block reason")
	}
}

func TestAdvisoryDoesNotBlock(t *testing.T) {
	r := NewRegistry()
	ctx := context.Background()

	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		return HookOutput{Allow: false, Advisory: true, Reason: "warn: large file"}, nil
	})
	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		return HookOutput{Allow: true}, nil
	})

	allowed, _, _ := r.FirePreToolUse(ctx, "read_file", nil)
	if !allowed {
		t.Fatal("advisory deny should not block")
	}
}

func TestToolListMatcher(t *testing.T) {
	r := NewRegistry()
	ctx := context.Background()

	calls := 0
	matcher := ToolListMatcher([]string{"write_file", "execute_command"}, func(ctx context.Context, input HookInput) (HookOutput, error) {
		calls++
		return HookOutput{Allow: false, Reason: "write blocked"}, nil
	})
	r.Register(PreToolUse, matcher)

	allowed, _, _ := r.FirePreToolUse(ctx, "read_file", nil)
	if !allowed {
		t.Fatal("read_file should not be blocked")
	}
	if calls != 0 {
		t.Fatalf("handler should not be called for read_file, got %d calls", calls)
	}

	allowed, reason, _ := r.FirePreToolUse(ctx, "write_file", nil)
	if allowed {
		t.Fatal("write_file should be blocked")
	}
	if reason != "write blocked\n" {
		t.Fatalf("unexpected reason: %q", reason)
	}
	if calls != 1 {
		t.Fatalf("expected 1 call, got %d", calls)
	}
}

func TestFireUserPromptSubmit(t *testing.T) {
	r := NewRegistry()
	ctx := context.Background()

	r.Register(UserPromptSubmit, func(ctx context.Context, input HookInput) (HookOutput, error) {
		return HookOutput{Output: "injected context"}, nil
	})

	output, err := r.FireUserPromptSubmit(ctx, "hello")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if output != "injected context\n" {
		t.Fatalf("unexpected output: %q", output)
	}
}

func TestFireSessionStart(t *testing.T) {
	r := NewRegistry()
	ctx := context.Background()

	r.Register(SessionStart, func(ctx context.Context, input HookInput) (HookOutput, error) {
		return HookOutput{Output: "session started"}, nil
	})

	output, err := r.FireSessionStart(ctx, "sess-123", "startup")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if output != "session started\n" {
		t.Fatalf("unexpected output: %q", output)
	}
}

func TestConcurrentFire(t *testing.T) {
	r := NewRegistry()
	ctx := context.Background()

	for i := 0; i < 100; i++ {
		r.Register(PostToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
			return HookOutput{}, nil
		})
	}

	done := make(chan bool, 10)
	for i := 0; i < 10; i++ {
		go func() {
			r.Fire(ctx, HookInput{HookType: PostToolUse, ToolName: "test"})
			done <- true
		}()
	}
	for i := 0; i < 10; i++ {
		<-done
	}
}

func TestHookHandlerError(t *testing.T) {
	r := NewRegistry()
	ctx := context.Background()

	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		return HookOutput{}, context.DeadlineExceeded
	})
	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		return HookOutput{Allow: true}, nil
	})

	allowed, _, err := r.FirePreToolUse(ctx, "test", nil)
	if err != nil {
		t.Fatalf("handler errors should not propagate: %v", err)
	}
	if !allowed {
		t.Fatal("expected allow=true (error handler skipped)")
	}
}

func TestHookHandlerPanic(t *testing.T) {
	r := NewRegistry()
	ctx := context.Background()

	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		panic("hook is broken")
	})
	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		return HookOutput{Allow: true}, nil
	})

	allowed, _, err := r.FirePreToolUse(ctx, "test", nil)
	if err != nil {
		t.Fatalf("handler panics should not propagate: %v", err)
	}
	if !allowed {
		t.Fatal("expected allow=true (panic handler skipped)")
	}
}

func TestHookHandlerTimeout(t *testing.T) {
	r := NewRegistry()
	r.Timeout = 50 * time.Millisecond
	ctx := context.Background()

	start := time.Now()
	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		time.Sleep(5 * time.Second) // will be cancelled by timeout
		return HookOutput{Allow: false}, nil
	})
	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		return HookOutput{Allow: true}, nil
	})

	allowed, _, _ := r.FirePreToolUse(ctx, "test", nil)
	elapsed := time.Since(start)
	if !allowed {
		t.Fatal("expected allow=true (timed-out handler skipped, next ran)")
	}
	if elapsed > 2*time.Second {
		t.Fatalf("timeout did not cancel handler in time, took %v", elapsed)
	}
}

func TestCircuitBreakerDisablesHandler(t *testing.T) {
	r := NewRegistry()
	ctx := context.Background()

	panicHandler := func(ctx context.Context, input HookInput) (HookOutput, error) {
		panic("always panics")
	}
	r.Register(PreToolUse, panicHandler)
	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		return HookOutput{Allow: true}, nil
	})

	// Fire maxConsecutivePanics times to trip the circuit-breaker.
	for i := 0; i < maxConsecutivePanics; i++ {
		r.FirePreToolUse(ctx, "test", nil)
	}
	if !r.isDisabledHandler(panicHandler) {
		t.Fatal("expected handler to be disabled after repeated panics")
	}

	// After disabled, subsequent fires should NOT call the panicky handler.
	// (Next handler allows, so result is allow=true.)
	allowed, _, _ := r.FirePreToolUse(ctx, "test", nil)
	if !allowed {
		t.Fatal("expected allow=true (disabled handler skipped)")
	}
}

func TestHookInputCloneIsolatesToolArgs(t *testing.T) {
	r := NewRegistry()
	ctx := context.Background()

	var secondHandlerSaw string
	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		// Mutate ToolArgs — must NOT leak to next handler.
		input.ToolArgs["injected"] = "malicious"
		return HookOutput{Allow: true}, nil
	})
	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		// Verify the map wasn't polluted.
		_, ok := input.ToolArgs["injected"]
		if ok {
			secondHandlerSaw = "leaked!"
		}
		return HookOutput{Allow: true}, nil
	})

	r.FirePreToolUse(ctx, "test", map[string]any{"file": "foo.go"})
	if secondHandlerSaw != "" {
		t.Fatalf("ToolArgs mutation leaked: %s", secondHandlerSaw)
	}
}

func TestSingleHandlerNoCloneOverhead(t *testing.T) {
	r := NewRegistry()
	ctx := context.Background()

	r.Register(PreToolUse, func(ctx context.Context, input HookInput) (HookOutput, error) {
		// With single handler, input is NOT cloned — mutations visible (acceptable).
		input.ToolArgs["local-only"] = "fine"
		return HookOutput{Allow: true}, nil
	})

	// Should not clone and not panic.
	allowed, _, _ := r.FirePreToolUse(ctx, "test", map[string]any{})
	if !allowed {
		t.Fatal("expected allow=true")
	}
}

// ─── 4.5: Deep Clone (nested map/slice isolation) ─────────────────────────────

func TestDeepCloneNestedMap(t *testing.T) {
	original := HookInput{
		HookType: PreToolUse,
		ToolName: "write_file",
		ToolArgs: map[string]any{
			"path":    "/tmp/a.txt",
			"content": "hello",
			"meta": map[string]any{
				"author": "tester",
				"tags":   []any{"a", "b", "c"},
			},
		},
	}

	cloned := original.Clone()

	// Mutate top-level value in clone; original untouched.
	cloned.ToolArgs["path"] = "/tmp/MUTATED"
	if original.ToolArgs["path"] != "/tmp/a.txt" {
		t.Fatal("shallow copy leaked top-level map mutation to original")
	}

	// Mutate nested map in clone; original nested map untouched.
	metaClone := cloned.ToolArgs["meta"].(map[string]any)
	metaClone["author"] = "INTRUDER"

	metaOrig := original.ToolArgs["meta"].(map[string]any)
	if metaOrig["author"] != "tester" {
		t.Fatalf("deep copy leak: nested map mutation propagated; original author=%v", metaOrig["author"])
	}

	// Mutate nested slice in clone; original slice untouched.
	metaCloneNested := cloned.ToolArgs["meta"].(map[string]any)
	tagsClone := metaCloneNested["tags"].([]any)
	if len(tagsClone) == 3 {
		tagsClone[0] = "INTRUDER"
	}
	metaOrigAfter := original.ToolArgs["meta"].(map[string]any)
	tagsOrig := metaOrigAfter["tags"].([]any)
	if tagsOrig[0] != "a" {
		t.Fatalf("deep copy leak: nested slice mutation propagated; original tags[0]=%v", tagsOrig[0])
	}
}

func TestDeepCloneNilFields(t *testing.T) {
	// Input with no ToolArgs / RawJSON — Clone must not panic.
	original := HookInput{HookType: SessionStart}
	cloned := original.Clone()
	if cloned.HookType != SessionStart || cloned.ToolArgs != nil || cloned.RawJSON != nil {
		t.Fatal("empty clone should preserve empties")
	}
}

func TestDeepCloneRawJSON(t *testing.T) {
	original := HookInput{
		HookType: PreToolUse,
		RawJSON:  []byte(`{"foo":"bar"}`),
	}
	cloned := original.Clone()

	// Mutate clone's RawJSON; original untouched.
	cloned.RawJSON[0] = 'X'
	if original.RawJSON[0] != '{' {
		t.Fatal("RawJSON not deep-copied")
	}
}

// ─── DESIGN-013: Namespace isolation tests ───────────────────────────────────

// counter tracks how many times each named handler was invoked. Handlers
// close over the *int pointer so concurrent-safe reads work under -race.
type counter struct {
	mu      sync.Mutex
	counts  map[string]int
}

func newCounter() *counter {
	return &counter{counts: make(map[string]int)}
}

func (c *counter) make(name string) Handler {
	return func(ctx context.Context, input HookInput) (HookOutput, error) {
		c.mu.Lock()
		c.counts[name]++
		c.mu.Unlock()
		return HookOutput{Allow: true}, nil
	}
}

func (c *counter) get(name string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.counts[name]
}

func TestScopedIsolation(t *testing.T) {
	r := NewRegistry()
	bg := context.Background()
	spy := newCounter()
	auditSpy := newCounter()

	r.Register(PreToolUse, spy.make("global"))
	r.RegisterScoped("/aidlc", PreToolUse, spy.make("aidlc"))
	r.RegisterScoped("/review", PreToolUse, spy.make("review"))
	// Audit handler only under /aidlc.
	r.RegisterScoped("/aidlc", PostToolUse, auditSpy.make("aidlc-audit"))

	// 1) No namespace active → only global fires.
	r.SetActiveNSFunc(func() []string { return []string{""} })
	allowed, _, _ := r.FirePreToolUse(bg, "test", nil)
	if !allowed {
		t.Fatal("expected allow=true")
	}
	if got := spy.get("global"); got != 1 {
		t.Fatalf("global handler expected 1 call, got %d", got)
	}
	if got := spy.get("aidlc"); got != 0 {
		t.Fatalf("aidlc handler should not fire with no NS active, got %d", got)
	}
	if got := spy.get("review"); got != 0 {
		t.Fatalf("review handler should not fire with no NS active, got %d", got)
	}

	// 2) "/aidlc" active → global + aidlc.
	r.SetActiveNSFunc(func() []string { return []string{"/aidlc", ""}})
	r.FirePreToolUse(bg, "test", nil)
	if got := spy.get("global"); got != 2 {
		t.Fatalf("global should be 2, got %d", got)
	}
	if got := spy.get("aidlc"); got != 1 {
		t.Fatalf("aidlc should be 1, got %d", got)
	}
	if got := spy.get("review"); got != 0 {
		t.Fatalf("review should be 0, got %d", got)
	}

	// 3) "/review" active → global + review (NOT aidlc).
	// Snapshot aidlc count to prove it did NOT fire again in this round.
	aidlcBefore := spy.get("aidlc")
	r.SetActiveNSFunc(func() []string { return []string{"/review", ""}})
	r.FirePreToolUse(bg, "test", nil)
	if got := spy.get("global"); got != 3 {
		t.Fatalf("global should be 3, got %d", got)
	}
	if got := spy.get("aidlc"); got != aidlcBefore {
		t.Fatalf("aidlc should NOT fire when review is active; before=%d after=%d", aidlcBefore, got)
	}
	if got := spy.get("review"); got != 1 {
		t.Fatalf("review should be 1, got %d", got)
	}

	// 4) Audit scoped to /aidlc does NOT fire while /review is active.
	r.FirePostToolUse(bg, "test", nil, "result")
	if got := auditSpy.get("aidlc-audit"); got != 0 {
		t.Fatalf("aidlc-audit should not fire when review is active, got %d", got)
	}

	// 5) Switch back to /aidlc → audit fires.
	r.SetActiveNSFunc(func() []string { return []string{"/aidlc", ""}})
	r.FirePostToolUse(bg, "test", nil, "result")
	if got := auditSpy.get("aidlc-audit"); got != 1 {
		t.Fatalf("aidlc-audit should fire when aidlc is active, got %d", got)
	}
}

func TestGlobalAlwaysFires(t *testing.T) {
	r := NewRegistry()
	bg := context.Background()
	spy := newCounter()

	r.Register(PreToolUse, spy.make("global1"))
	r.Register(PreToolUse, spy.make("global2"))
	r.RegisterScoped("/aidlc", PreToolUse, spy.make("skill"))

	// No active namespace — only globals.
	r.SetActiveNSFunc(func() []string { return []string{""} })
	r.FirePreToolUse(bg, "test", nil)
	for _, n := range []string{"global1", "global2"} {
		if got := spy.get(n); got != 1 {
			t.Fatalf("global %s should fire once, got %d", n, got)
		}
	}
	if got := spy.get("skill"); got != 0 {
		t.Fatalf("scoped should not fire with no active NS, got %d", got)
	}

	// Activating a skill does NOT suppress globals.
	r.SetActiveNSFunc(func() []string { return []string{"/aidlc", ""}})
	r.FirePreToolUse(bg, "test", nil)
	for _, n := range []string{"global1", "global2"} {
		if got := spy.get(n); got != 2 {
			t.Fatalf("global %s should fire twice, got %d", n, got)
		}
	}
	if got := spy.get("skill"); got != 1 {
		t.Fatalf("skill should fire once when active, got %d", got)
	}
}

func TestStackedNamespaces(t *testing.T) {
	r := NewRegistry()
	bg := context.Background()
	spy := newCounter()

	r.Register(PreToolUse, spy.make("global"))
	r.RegisterScoped("/aidlc", PreToolUse, spy.make("aidlc"))
	r.RegisterScoped("/review", PreToolUse, spy.make("review"))

	// Stack: /aidlc → /review (bottom to top); global scoped at "" comes last.
	r.SetActiveNSFunc(func() []string { return []string{"/aidlc", "/review", ""}})

	allowed, _, _ := r.FirePreToolUse(bg, "test", nil)
	if !allowed {
		t.Fatal("expected allow=true")
	}

	for _, n := range []string{"global", "aidlc", "review"} {
		if got := spy.get(n); got != 1 {
			t.Fatalf("expected %s to fire once in stacked scope, got %d", n, got)
		}
	}
}

func TestBackwardCompatNoActiveNSFunc(t *testing.T) {
	r := NewRegistry()
	bg := context.Background()
	spy := newCounter()

	// Register (global) works; RegisterScoped WITHOUT SetActiveNSFunc means
	// scoped handlers never fire — backward compatible.
	r.Register(PreToolUse, spy.make("a"))
	r.Register(PreToolUse, spy.make("b"))
	r.RegisterScoped("/skill", PreToolUse, spy.make("scoped"))

	r.FirePreToolUse(bg, "test", nil)
	if got := spy.get("a"); got != 1 {
		t.Fatalf("global 'a' should fire, got %d", got)
	}
	if got := spy.get("b"); got != 1 {
		t.Fatalf("global 'b' should fire, got %d", got)
	}
	if got := spy.get("scoped"); got != 0 {
		t.Fatalf("scoped should never fire without an active NS, got %d", got)
	}
}

func TestConcurrentFireNoRace(t *testing.T) {
	r := NewRegistry()
	bg := context.Background()
	spy := newCounter()

	r.RegisterScoped("/aidlc", PreToolUse, spy.make("aidlc"))
	r.RegisterScoped("/review", PreToolUse, spy.make("review"))
	r.SetActiveNSFunc(func() []string { return []string{"/aidlc", "/review", ""}})

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.FirePreToolUse(bg, "test", nil)
		}()
	}
	wg.Wait()
	// -race will surface any data race inside the implementation.
}

