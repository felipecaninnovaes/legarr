package auth

import "time"

// Knobs for the tests of the exported API, which use the real store: it
// imports this package, so they live in auth_test.

func (s *Service) SetNow(now func() time.Time) { s.now = now }

// OnCheck runs f right after each password check.
func (s *Service) OnCheck(f func()) {
	s.check = func(hash, password string) (bool, error) {
		ok, err := checkPassword(hash, password)
		f()
		return ok, err
	}
}

func LowerCost(n int) (restore func()) { return lowerCost(n) }
