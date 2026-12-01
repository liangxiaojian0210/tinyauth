package service

import (
	"context"
	"errors"
	"testing"

	"github.com/steveiliop56/ding"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tinyauthapp/tinyauth/internal/model"
	"github.com/tinyauthapp/tinyauth/internal/repository"
	"github.com/tinyauthapp/tinyauth/internal/repository/memory"
	"github.com/tinyauthapp/tinyauth/internal/test"
	"github.com/tinyauthapp/tinyauth/internal/utils/logger"
	"golang.org/x/crypto/bcrypt"
)

type failingStore struct {
	repository.Store
}

func (f *failingStore) GetUserByUsername(context.Context, string) (repository.User, error) {
	return repository.User{}, errors.New("database unavailable")
}

func newTestAuthService(t *testing.T, store repository.Store, mutate func(*model.Config)) *AuthService {
	t.Helper()

	log := logger.NewLogger().WithTestConfig()
	log.Init()

	cfg, runtime := test.CreateTestConfigs(t)
	if mutate != nil {
		mutate(&cfg)
	}

	ctx := context.Background()
	dg := ding.New(ctx)

	broker := NewOAuthBrokerService(OAuthBrokerServiceInput{
		Log:     log,
		Runtime: &runtime,
		Ctx:     ctx,
	})

	policyEngine, err := NewPolicyEngine(PolicyEngineInput{
		Log:    log,
		Config: &cfg,
	})
	require.NoError(t, err)

	svc, err := NewAuthService(AuthServiceInput{
		Log:          log,
		Config:       &cfg,
		Runtime:      &runtime,
		Ctx:          ctx,
		Ding:         dg,
		LDAP:         nil,
		Queries:      store,
		OAuthBroker:  broker,
		Tailscale:    nil,
		PolicyEngine: policyEngine,
	})
	require.NoError(t, err)

	return svc
}

func TestAuthServiceLocalUsers(t *testing.T) {
	ctx := context.Background()

	hash, err := bcrypt.GenerateFromPassword([]byte("password"), bcrypt.DefaultCost)
	require.NoError(t, err)

	t.Run("GetLocalUser returns database user and attributes", func(t *testing.T) {
		store := memory.New()
		_, err := store.CreateUser(ctx, repository.CreateUserParams{
			Username:     "alice",
			PasswordHash: string(hash),
			Attributes:   `{"name":"Alice Smith","email":"alice@example.com"}`,
		})
		require.NoError(t, err)

		svc := newTestAuthService(t, store, nil)

		user, err := svc.GetLocalUser(ctx, "alice")
		require.NoError(t, err)
		assert.Equal(t, "alice", user.Username)
		assert.Equal(t, "Alice Smith", user.Attributes.Name)
		assert.Equal(t, "alice@example.com", user.Attributes.Email)
	})

	t.Run("disabled user is not found", func(t *testing.T) {
		store := memory.New()
		_, err := store.CreateUser(ctx, repository.CreateUserParams{
			Username:     "alice",
			PasswordHash: string(hash),
			Disabled:     true,
		})
		require.NoError(t, err)

		svc := newTestAuthService(t, store, nil)

		_, err = svc.GetLocalUser(ctx, "alice")
		assert.ErrorIs(t, err, ErrUserNotFound)
	})

	t.Run("disabled local user does not fall back to ldap", func(t *testing.T) {
		store := memory.New()
		_, err := store.CreateUser(ctx, repository.CreateUserParams{
			Username:     "alice",
			PasswordHash: string(hash),
			Disabled:     true,
		})
		require.NoError(t, err)

		svc := newTestAuthService(t, store, nil)

		_, err = svc.SearchUser(ctx, "alice")
		assert.ErrorIs(t, err, ErrUserNotFound)

		_, err = svc.lookupLocalUser(ctx, "alice")
		assert.ErrorIs(t, err, ErrUserDisabled)
	})

	t.Run("database error is propagated", func(t *testing.T) {
		svc := newTestAuthService(t, &failingStore{Store: memory.New()}, nil)

		_, err := svc.GetLocalUser(ctx, "alice")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "database unavailable")
	})

	t.Run("invalid attributes json does not block login", func(t *testing.T) {
		store := memory.New()
		_, err := store.CreateUser(ctx, repository.CreateUserParams{
			Username:     "alice",
			PasswordHash: string(hash),
			Attributes:   "not-json",
		})
		require.NoError(t, err)

		svc := newTestAuthService(t, store, nil)

		user, err := svc.GetLocalUser(ctx, "alice")
		require.NoError(t, err)
		assert.Empty(t, user.Attributes.Name)
		assert.Empty(t, user.Attributes.Email)
	})

	t.Run("config users are ignored", func(t *testing.T) {
		svc := newTestAuthService(t, memory.New(), func(c *model.Config) {
			c.Auth.Users = []string{"configuser:" + string(hash)}
		})

		_, err := svc.SearchUser(ctx, "configuser")
		assert.ErrorIs(t, err, ErrUserNotFound)
	})

	t.Run("password check succeeds and fails", func(t *testing.T) {
		store := memory.New()
		_, err := store.CreateUser(ctx, repository.CreateUserParams{
			Username:     "alice",
			PasswordHash: string(hash),
		})
		require.NoError(t, err)

		svc := newTestAuthService(t, store, nil)

		search, err := svc.SearchUser(ctx, "alice")
		require.NoError(t, err)

		require.NoError(t, svc.CheckUserPassword(ctx, *search, "password"))
		require.Error(t, svc.CheckUserPassword(ctx, *search, "wrong"))
	})

	t.Run("malformed password hash fails cleanly", func(t *testing.T) {
		store := memory.New()
		_, err := store.CreateUser(ctx, repository.CreateUserParams{
			Username:     "alice",
			PasswordHash: "not-bcrypt",
		})
		require.NoError(t, err)

		svc := newTestAuthService(t, store, nil)

		search, err := svc.SearchUser(ctx, "alice")
		require.NoError(t, err)
		assert.Error(t, svc.CheckUserPassword(ctx, *search, "password"))
	})
}

func TestIsEmailWhitelistedUsesProviderSpecificList(t *testing.T) {
	log := logger.NewLogger().WithTestConfig()
	log.Init()

	policyEngine, err := NewPolicyEngine(PolicyEngineInput{
		Log: log,
		Config: &model.Config{
			Auth: model.AuthConfig{
				ACLs: model.ACLsConfig{
					Policy: string(PolicyAllow),
				},
			},
		},
	})

	require.NoError(t, err)

	auth := &AuthService{
		log: log,
		runtime: &model.RuntimeConfig{
			OAuthWhitelist: []string{"global@example.com"},
			OAuthProviders: map[string]model.OAuthServiceConfig{
				"github": {
					Whitelist: []string{"github@example.com"},
				},
				"pocketid": {
					Whitelist: []string{"pocket@example.com"},
				},
				"gitlab": {
					Whitelist: []string{},
				},
			},
		},
		policyEngine: policyEngine,
	}

	assert.True(t, auth.IsEmailWhitelisted("github", "github@example.com"))
	assert.False(t, auth.IsEmailWhitelisted("github", "pocket@example.com"))
	assert.True(t, auth.IsEmailWhitelisted("pocketid", "pocket@example.com"))
	assert.True(t, auth.IsEmailWhitelisted("google", "global@example.com"))
	assert.True(t, auth.IsEmailWhitelisted("gitlab", "global@example.com"))
	assert.False(t, auth.IsEmailWhitelisted("gitlab", "unknown@example.com"))
}
