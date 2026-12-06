package apitokens

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

func User(r *web.Request) (*models.User, error) {
	token := r.BearerToken()
	if token == "" {
		return nil, nil
	}

	sum := sha256.Sum256([]byte(token))
	hash := hex.EncodeToString(sum[:])

	user, err := model.Query[models.User]().WhereEq("api_token_hash", hash).First(r)

	return auth.Found(&user, err)
}

func Store(r *web.Request) *web.Response {
	user := models.CurrentUser(r)

	rawBytes := make([]byte, 24)
	if _, err := rand.Read(rawBytes); err != nil {
		return web.Fail(err)
	}

	plainToken := "mg_" + hex.EncodeToString(rawBytes)
	sum := sha256.Sum256([]byte(plainToken))
	hash := hex.EncodeToString(sum[:])
	prefix := plainToken[:11]

	user.APITokenHash = &hash
	user.APITokenPrefix = &prefix
	if err := model.Save(r, user); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "newApiToken", plainToken)
	inertia.Flash(r, "toast", "New API token generated. Copy it now — it won't be shown again.")

	return web.RedirectRoute("settings.show")
}

func Destroy(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	user.APITokenHash = nil
	user.APITokenPrefix = nil
	if err := model.Save(r, user); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "API token revoked.")

	return web.RedirectRoute("settings.show")
}
