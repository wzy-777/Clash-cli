// Package script evaluates JavaScript profile extensions with goja.
package script

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

const DefaultTimeout = 2 * time.Second

var ErrTimeout = errors.New("script timed out")

type Console func(level, message string)

// Evaluate runs source and calls its main(config) entry point. A script that
// returns undefined or null keeps the profile; anything but an object fails.
func Evaluate(ctx context.Context, source string, config map[string]any, console Console) (map[string]any, error) {
	return evaluate(ctx, source, config, console, DefaultTimeout)
}

func evaluate(ctx context.Context, source string, config map[string]any, console Console, timeout time.Duration) (map[string]any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	vm := goja.New()
	stringify := jsonStringify(vm)
	installConsole(vm, stringify, console)
	return guarded(ctx, parent, vm, func() (map[string]any, error) {
		entry, err := entryPoint(vm, source)
		if err != nil {
			return nil, err
		}
		configJSON, err := json.Marshal(config)
		if err != nil {
			return nil, fmt.Errorf("script: encode profile: %w", err)
		}
		argument, err := jsonParse(vm, string(configJSON))
		if err != nil {
			return nil, err
		}
		result, err := entry(goja.Undefined(), argument)
		if err != nil {
			return nil, describe(err)
		}
		return configuration(vm, stringify, result, config)
	})
}

func guarded(ctx, parent context.Context, vm *goja.Runtime, run func() (map[string]any, error)) (map[string]any, error) {
	done := make(chan struct{})
	var waiter sync.WaitGroup
	waiter.Add(1)
	go func() {
		defer waiter.Done()
		select {
		case <-ctx.Done():
			vm.Interrupt(ctx.Err())
		case <-done:
		}
	}()
	value, err := run()
	close(done)
	waiter.Wait()
	vm.ClearInterrupt()
	if err == nil {
		return value, nil
	}
	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		if parent.Err() != nil {
			return nil, fmt.Errorf("script cancelled: %w", parent.Err())
		}
		return nil, ErrTimeout
	}
	return nil, err
}

func entryPoint(vm *goja.Runtime, source string) (goja.Callable, error) {
	program, compileErr := goja.Compile("script.js", source, false)
	if compileErr != nil {
		return bareFunction(vm, source, compileErr)
	}
	value, err := vm.RunProgram(program)
	if err != nil {
		return nil, describe(err)
	}
	if callable, ok := goja.AssertFunction(value); ok {
		return callable, nil
	}
	if callable, ok := goja.AssertFunction(vm.Get("main")); ok {
		return callable, nil
	}
	lexical, err := vm.RunString("main")
	if err == nil {
		if callable, ok := goja.AssertFunction(lexical); ok {
			return callable, nil
		}
	}
	return nil, errors.New("script does not define main()")
}

func bareFunction(vm *goja.Runtime, source string, compileErr error) (goja.Callable, error) {
	program, err := goja.Compile("script.js", "("+source+")", false)
	if err != nil {
		return nil, describe(compileErr)
	}
	value, err := vm.RunProgram(program)
	if err != nil {
		return nil, describe(err)
	}
	if callable, ok := goja.AssertFunction(value); ok {
		return callable, nil
	}
	return nil, errors.New("script does not define main()")
}

func configuration(vm *goja.Runtime, stringify goja.Callable, value goja.Value, config map[string]any) (map[string]any, error) {
	if object, ok := value.(*goja.Object); ok {
		if _, callable := goja.AssertFunction(object.Get("then")); callable {
			if promise, ok := object.Export().(*goja.Promise); ok {
				switch promise.State() {
				case goja.PromiseStateFulfilled:
					value = promise.Result()
				case goja.PromiseStateRejected:
					return nil, fmt.Errorf("script rejected: %s", describeValue(stringify, promise.Result()))
				default:
					return nil, errors.New("main() returned a Promise that did not settle")
				}
			}
		}
	}
	if goja.IsUndefined(value) || goja.IsNull(value) {
		return config, nil
	}
	if stringify == nil {
		return nil, errors.New("script: JSON.stringify is unavailable")
	}
	encoded, err := stringify(goja.Undefined(), value)
	if err != nil {
		return nil, describe(err)
	}
	if goja.IsUndefined(encoded) || goja.IsNull(encoded) {
		return nil, errors.New("script returned a value that is not JSON")
	}
	var decoded any
	decoder := json.NewDecoder(strings.NewReader(encoded.String()))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		return nil, fmt.Errorf("script: decode result: %w", err)
	}
	document, ok := normalize(decoded).(map[string]any)
	if !ok {
		return nil, errors.New("script did not return a configuration object")
	}
	return document, nil
}

func normalize(value any) any {
	switch typed := value.(type) {
	case json.Number:
		if integer, err := typed.Int64(); err == nil {
			return integer
		}
		if decimal, err := typed.Float64(); err == nil {
			return decimal
		}
		return typed.String()
	case []any:
		for index := range typed {
			typed[index] = normalize(typed[index])
		}
		return typed
	case map[string]any:
		for key, item := range typed {
			typed[key] = normalize(item)
		}
		return typed
	default:
		return value
	}
}

func installConsole(vm *goja.Runtime, stringify goja.Callable, console Console) {
	object := vm.NewObject()
	for _, level := range []string{"log", "info", "warn", "error", "debug", "trace"} {
		level := level
		_ = object.Set(level, func(call goja.FunctionCall) goja.Value {
			if console == nil {
				return goja.Undefined()
			}
			parts := make([]string, 0, len(call.Arguments))
			for _, argument := range call.Arguments {
				parts = append(parts, formatValue(stringify, argument))
			}
			console(level, strings.Join(parts, " "))
			return goja.Undefined()
		})
	}
	_ = vm.Set("console", object)
}

func describeValue(stringify goja.Callable, value goja.Value) string {
	if object, ok := value.(*goja.Object); ok {
		message := object.Get("message")
		if message != nil && !goja.IsUndefined(message) {
			if stack := object.Get("stack"); stack != nil && !goja.IsUndefined(stack) && stack.String() != "" {
				return message.String() + "\n" + stack.String()
			}
			return message.String()
		}
	}
	return formatValue(stringify, value)
}

func formatValue(stringify goja.Callable, value goja.Value) string {
	if goja.IsUndefined(value) {
		return "undefined"
	}
	if goja.IsNull(value) {
		return "null"
	}
	if text, ok := value.Export().(string); ok {
		return text
	}
	if stringify != nil {
		if encoded, err := stringify(goja.Undefined(), value); err == nil && !goja.IsUndefined(encoded) {
			return encoded.String()
		}
	}
	return value.String()
}

func jsonStringify(vm *goja.Runtime) goja.Callable {
	jsonObject := vm.Get("JSON")
	if jsonObject == nil {
		return nil
	}
	callable, _ := goja.AssertFunction(jsonObject.ToObject(vm).Get("stringify"))
	return callable
}

func jsonParse(vm *goja.Runtime, source string) (goja.Value, error) {
	jsonObject := vm.Get("JSON")
	if jsonObject == nil {
		return nil, errors.New("script: JSON.parse is unavailable")
	}
	callable, ok := goja.AssertFunction(jsonObject.ToObject(vm).Get("parse"))
	if !ok {
		return nil, errors.New("script: JSON.parse is unavailable")
	}
	return callable(goja.Undefined(), vm.ToValue(source))
}

func describe(err error) error {
	var exception *goja.Exception
	if errors.As(err, &exception) {
		return fmt.Errorf("script: %s", exception.String())
	}
	return err
}
