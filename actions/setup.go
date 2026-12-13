package actions

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"app/models"
)

// Accept the previous time slot too so a freshly printed code always lasts at least ten minutes.
func SetupCode(ctx context.Context, previous bool) string {
	key := config.From(ctx).App.Key
	if key == "" {
		return ""
	}
	slot := date.Now(ctx).Unix() / int64(10*time.Minute/time.Second)
	if previous {
		slot--
	}
	mac := hmac.New(sha256.New, []byte(key))
	fmt.Fprintf(mac, "magneto:owner-setup:%d", slot)
	return hex.EncodeToString(mac.Sum(nil)[:12])
}

func ValidSetupCode(ctx context.Context, input string) bool {
	return len(input) == 24 && (hmac.Equal([]byte(input), []byte(SetupCode(ctx, false))) || hmac.Equal([]byte(input), []byte(SetupCode(ctx, true))))
}

func CreateOwner(ctx context.Context, name, email, password string) (models.User, error) {
	hashed, err := hash.Make(ctx, password)
	if err != nil {
		return models.User{}, err
	}

	now := date.Now(ctx)
	owner := true
	user := models.User{
		RegistrationOwner: &owner,
		Name:              name,
		Email:             email,
		EmailVerifiedAt:   &now,
		Password:          hashed,
		Theme:             "orange",
		TrashEnabled:      true,
		DiskDisplayFormat: "simple",
		DiskDisplayType:   "free",
		NotifyOnComplete:  true,
	}
	err = model.Create(ctx, &user)
	return user, err
}
