package moduleapi_test

import (
	"context"
	"fmt"
	"net/http"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

func assistantSketch(ctx context.Context, services moduleapi.Services) error {
	host := services.AI()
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
	var _ = moduleapi.Route{Method: http.MethodGet, Path: "/conversations", Permission: moduleapi.PermViewReports, Handler: func(s moduleapi.Services) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { _ = assistantSketch(r.Context(), s) }
	}}
	fmt.Println("ok")
	// Output: ok
}
