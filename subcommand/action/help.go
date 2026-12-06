package action

import (
	"context"
)

// HelpAction represents an action that displays the help message.
type HelpAction struct {
	help func(context.Context) string
}

// Run executes the HelpAction by returning the help string.
func (a HelpAction) Run(ctx context.Context, args string) (string, error) {
	ctx, span := StartRunSpan(ctx, "action", "HelpAction.Run", args)
	defer span.End()
	return a.help(ctx), nil
}

// NewHelpAction creates a new HelpAction with the given help message.
func NewHelpAction(msg string) HelpAction {
	return NewDynamicHelpAction(func(context.Context) string { return msg })
}

// NewDynamicHelpAction creates a HelpAction that generates its message at runtime.
func NewDynamicHelpAction(help func(context.Context) string) HelpAction {
	return HelpAction{help: help}
}
