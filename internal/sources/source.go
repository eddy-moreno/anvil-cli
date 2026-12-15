// Package sources defines the inbox adapter each system implements.
// Every read and write goes through FoundryAI; nothing here calls Jira,
// Asana, Google, or an LLM directly.
package sources

import (
	"context"
	"errors"

	"github.com/eddy-moreno/anvil-cli/internal/model"
)

// ErrRemoteUnsupported means the source has no native status to change.
// Local state can still be saved by the caller.
var ErrRemoteUnsupported = errors.New("source has no remote status")

// Source lists, reads, replies, and optionally changes status.
type Source interface {
	Name() string
	List(ctx context.Context) ([]model.Item, error)
	Get(ctx context.Context, nativeID string) (model.Item, error)
	Reply(ctx context.Context, item model.Item, body string) error
	SetStatus(ctx context.Context, item model.Item, status model.Status) error
}
