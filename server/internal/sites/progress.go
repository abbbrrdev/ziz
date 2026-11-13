package sites

import "context"

// ProgressNotify lets app send short transient status text without coupling
// the sites package to a particular messenger.
type ProgressNotify func(context.Context, string, string)

func (s *Service) SetProgressNotify(fn ProgressNotify) { s.progress = fn }

func (s *Service) notifyProgress(ctx context.Context, owner, text string) {
	if s.progress != nil {
		s.progress(ctx, owner, text)
	}
}
