package maintenance

import "sync/atomic"

// State — потокобезопасное хранилище флага maintenance mode (п.11.2 ТЗ).
// Используется MaintenanceModeMiddleware для динамической проверки без перезапуска.
type State struct {
	enabled atomic.Bool
	message atomic.Value // string
}

func New(initial bool) *State {
	s := &State{}
	s.enabled.Store(initial)
	s.message.Store("")
	return s
}

func (s *State) IsEnabled() bool {
	return s.enabled.Load()
}

func (s *State) SetEnabled(enabled bool) {
	s.enabled.Store(enabled)
}

func (s *State) Message() string {
	if v, ok := s.message.Load().(string); ok {
		return v
	}
	return ""
}

func (s *State) SetMessage(msg string) {
	s.message.Store(msg)
}

