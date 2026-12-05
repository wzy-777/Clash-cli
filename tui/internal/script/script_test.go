package script

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func sampleConfig() map[string]any {
	return map[string]any{
		"mode":       "rule",
		"mixed-port": int64(7890),
		"proxies":    []any{map[string]any{"name": "a"}},
	}
}

func TestEvaluateEntryPointShapes(t *testing.T) {
	cases := map[string]string{
		"declaration": `function main(config) { config.mode = 'global'; return config }`,
		"lexical":     `const main = (config) => { config.mode = 'global'; return config; }`,
		"bare arrow":  `(config) => { config.mode = 'global'; return config }`,
		"global set":  `globalThis.main = function (config) { config.mode = 'global'; return config }`,
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			result, err := Evaluate(context.Background(), source, sampleConfig(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if result["mode"] != "global" {
				t.Fatalf("result = %+v", result)
			}
			if result["mixed-port"] != int64(7890) {
				t.Fatalf("number lost its JSON shape: %#v", result["mixed-port"])
			}
		})
	}
}

func TestEvaluateKeepsConfigWhenMainReturnsNothing(t *testing.T) {
	result, err := Evaluate(context.Background(), `function main(config) {}`, sampleConfig(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result["mode"] != "rule" {
		t.Fatalf("result = %+v", result)
	}
}

func TestEvaluateRejectsNonObjectResults(t *testing.T) {
	for _, source := range []string{
		`function main() { return 42 }`,
		`function main() { return [1, 2] }`,
		`function main() { return "text" }`,
	} {
		if _, err := Evaluate(context.Background(), source, sampleConfig(), nil); err == nil ||
			!strings.Contains(err.Error(), "configuration object") {
			t.Fatalf("source %q error = %v", source, err)
		}
	}
}

func TestEvaluateReportsScriptErrors(t *testing.T) {
	if _, err := Evaluate(context.Background(), `function main( {`, sampleConfig(), nil); err == nil {
		t.Fatal("syntax error was accepted")
	}
	_, err := Evaluate(context.Background(), `function main() { throw new Error('bad profile') }`, sampleConfig(), nil)
	if err == nil || !strings.Contains(err.Error(), "bad profile") {
		t.Fatalf("error = %v", err)
	}
	if _, err := Evaluate(context.Background(), `const value = 1`, sampleConfig(), nil); err == nil ||
		!strings.Contains(err.Error(), "main()") {
		t.Fatalf("missing entry error = %v", err)
	}
}

func TestEvaluateCapturesConsole(t *testing.T) {
	var lines []string
	console := func(level, message string) {
		lines = append(lines, level+": "+message)
	}
	_, err := Evaluate(context.Background(),
		`function main(config) { console.log('a', 1); console.error({x: true}); return config }`,
		sampleConfig(), console)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || lines[0] != "log: a 1" || lines[1] != "error: {\"x\":true}" {
		t.Fatalf("console lines = %#v", lines)
	}
}

func TestEvaluateResolvesPromises(t *testing.T) {
	result, err := Evaluate(context.Background(),
		`async function main(config) { config.mode = 'global'; return config }`,
		sampleConfig(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result["mode"] != "global" {
		t.Fatalf("result = %+v", result)
	}
	if _, err := Evaluate(context.Background(),
		`async function main() { throw new Error('bad profile') }`,
		sampleConfig(), nil); err == nil || !strings.Contains(err.Error(), "bad profile") {
		t.Fatalf("rejection error = %v", err)
	}
	if _, err := Evaluate(context.Background(),
		`function main() { return new Promise(() => {}) }`,
		sampleConfig(), nil); err == nil || !strings.Contains(err.Error(), "did not settle") {
		t.Fatalf("pending promise error = %v", err)
	}
}

func TestEvaluateStopsRunawayScripts(t *testing.T) {
	for name, source := range map[string]string{
		"entry":     `function main() { while (true) {} }`,
		"top level": `while (true) {}`,
	} {
		t.Run(name, func(t *testing.T) {
			started := time.Now()
			_, err := evaluate(context.Background(), source, sampleConfig(), nil, 50*time.Millisecond)
			if !errors.Is(err, ErrTimeout) {
				t.Fatalf("error = %v, want ErrTimeout", err)
			}
			if time.Since(started) > 2*time.Second {
				t.Fatalf("timeout took %s", time.Since(started))
			}
		})
	}
}

func TestEvaluateHonoursCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := evaluate(ctx, `function main() { while (true) {} }`, sampleConfig(), nil, 5*time.Second)
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v", err)
	}
}
