package subcommand

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/johtani/smarthome/subcommand/action"
)

// HelpCmd is the command name for displaying help.
const HelpCmd = "help"

// NewHelpDefinition creates the definition for the help command.
func NewHelpDefinition() Definition {
	return Definition{
		Name:        HelpCmd,
		Description: "Display commands list",
		Factory:     NewHelpSubcommand,
	}
}

// NewHelpSubcommand creates a new Subcommand for the help command.
func NewHelpSubcommand(definition Definition, config Config) Subcommand {
	helpMessage := fmt.Sprintf("利用可能なコマンドは次の通りです\n%scommit: %s\n", config.Commands.Help(), currentRevision())
	return Subcommand{
		Definition: definition,
		actions: []action.Action{
			action.NewDynamicHelpAction(func(ctx context.Context) string {
				return helpMessage + fmt.Sprintf("LLM model: %s\n", helpModel(ctx, config))
			}),
		},
	}
}

func helpModel(ctx context.Context, config Config) string {
	legacyModel := ""
	if strings.TrimSpace(config.LLM.Endpoint) != "" {
		legacyModel = strings.TrimSpace(config.LLM.Model)
	}
	if config.Resolver.Mode == ResolverModeDSPy && strings.TrimSpace(config.Resolver.DSPyEndpoint) != "" {
		// Keep help responsive even if the resolver is unreachable.
		models := newDSPyResolver(config.Resolver.DSPyEndpoint, time.Second).healthModels(ctx)
		if len(models) > 0 {
			return strings.Join(models, ", ")
		}
		if legacyModel != "" {
			return "legacy fallback: " + legacyModel + " (DSPy unavailable)"
		}
		return "DSPy unavailable"
	}
	if legacyModel != "" {
		return legacyModel
	}
	return "disabled"
}
