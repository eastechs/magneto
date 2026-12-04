package feature_test

import (
	"testing"

	"app/tests"
)

func TestRootRedirectsGuestsToLogin(t *testing.T) {
	client := tests.New(t)

	client.Get("/").AssertRedirect("/login")
}
