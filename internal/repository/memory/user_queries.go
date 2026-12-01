package memory

import (
	"context"
	"fmt"

	"github.com/tinyauthapp/tinyauth/internal/repository"
)

func (s *Store) CreateUser(_ context.Context, arg repository.CreateUserParams) (repository.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.users[arg.Username]; ok {
		return repository.User{}, fmt.Errorf("user %q already exists", arg.Username)
	}

	user := repository.User{
		Username:     arg.Username,
		PasswordHash: arg.PasswordHash,
		TotpSecret:   arg.TotpSecret,
		Attributes:   arg.Attributes,
		Disabled:     arg.Disabled,
	}
	s.users[arg.Username] = user
	return user, nil
}

func (s *Store) GetUserByUsername(_ context.Context, username string) (repository.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, ok := s.users[username]
	if !ok || user.Disabled {
		return repository.User{}, repository.ErrNotFound
	}
	return user, nil
}
