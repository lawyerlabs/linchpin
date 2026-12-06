package moduleapi_test

import (
	"context"
	"fmt"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

// assistantSketch shows a module reaching host AI services through pkg/moduleapi only.
func assistantSketch(ctx context.Context, host moduleapi.AIServices) error {
	matters, err := host.Matters().Search(ctx, "lease")
	if err != nil {
		return err
	}
	history, err := host.ChatHistory().List(ctx, []string{"matter"})
	if err != nil {
		return err
	}
	fmt.Println(len(matters), len(history))
	return nil
}

func ExampleAIServices() {
	// Compile-only: the signature check above is what this example guarantees.
	var _ = assistantSketch
	fmt.Println("ok")
	// Output: ok
}
