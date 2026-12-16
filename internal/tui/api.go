package tui

import (
	"context"

	"github.com/eddy-moreno/anvil-cli/internal/model"
)

// API is the inbox the session drives. *app.App implements it.
type API interface {
	List(ctx context.Context, f model.Filter) ([]model.Item, []string, error)
	Get(ctx context.Context, id string) (model.Item, error)
	Suggest(ctx context.Context, it model.Item) (model.Suggestion, error)
	SaveTriage(ctx context.Context, id string, sug model.Suggestion) error
	Draft(ctx context.Context, it model.Item) (string, error)
	Send(ctx context.Context, it model.Item, body string) error
	SetStatus(ctx context.Context, it model.Item, st model.Status, remote bool) error
	Doctor(ctx context.Context) (string, error)
	Ask(ctx context.Context, question string) (string, error)
	SaveToken(token string) error
}
