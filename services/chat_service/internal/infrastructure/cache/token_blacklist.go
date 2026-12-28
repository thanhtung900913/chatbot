package cache

import (
	"context"
	"fmt"

	"github.com/redis/go-redis/v9"
)

// blacklistKeyPrefix must match auth_service so revoked access tokens
// are rejected immediately across services.
const blacklistKeyPrefix = "auth:blacklist:"

type TokenBlacklist struct {
	client *redis.Client
}

func NewTokenBlacklist(client *redis.Client) *TokenBlacklist {
	return &TokenBlacklist{
		client: client,
	}
}

func (b *TokenBlacklist) IsBlacklisted(ctx context.Context, jti string) (bool, error) {
	if jti == "" {
		return false, nil
	}

	count, err := b.client.Exists(ctx, blacklistKeyPrefix+jti).Result()
	if err != nil {
		return false, fmt.Errorf("check blacklisted token: %w", err)
	}

	return count > 0, nil
}
