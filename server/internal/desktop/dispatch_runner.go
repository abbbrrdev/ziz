package desktop

import "context"

// DispatchRunner is the single engine for real computers (задача 45 removed
// the old screenshot/`computer`-tool engine without a fallback). A client
// that has never reported an agent-desktop version on its poll — an
// un-updated or unbuilt Ziz Desktop — gets a friendly refusal instead of any
// attempt to drive it blind.
type DispatchRunner struct {
	AgentDesktop Runner
}

func (d *DispatchRunner) Run(ctx context.Context, instruction string, dev Hands, info Info) (string, error) {
	if !info.AgentDesktop {
		return unsupportedClientMessage(info.OS), nil
	}
	return d.AgentDesktop.Run(ctx, instruction, dev, info)
}

// unsupportedClientMessage is what a person hears when their computer's Ziz
// Desktop can't be driven at all — too old to have shipped with
// agent-desktop embedded, or running from a dev build without it installed.
func unsupportedClientMessage(os string) string {
	switch os {
	case "windows":
		return "Обновите Ziz для Windows — управлять компьютером умеет только новая версия."
	case "mac":
		return "Обновите Ziz для Mac — управлять компьютером умеет только новая версия."
	default:
		return "На этом компьютере старая версия Ziz Desktop — обновите её, чтобы я мог им управлять."
	}
}
