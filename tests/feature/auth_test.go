package feature_test

import (
	"net/url"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/actions"
	"app/database/factories"
	"app/tests"
)

func TestFirstRunRedirectsLoginToOwnerSetupAndLocksAfterFirstUser(t *testing.T) {
	client := tests.New(t)

	client.Get("/login").AssertRedirect("/register")

	client.Post("/register", url.Values{
		"setup_code":            {actions.SetupCode(client.Context(), false)},
		"name":                  {"Dave"},
		"email":                 {"dave@example.com"},
		"password":              {"supersecret123"},
		"password_confirmation": {"supersecret123"},
	}).AssertRedirect("/transfers").AssertAuthenticated()

	client.AssertDatabaseHas("users", db.Values{
		"email": "dave@example.com",
	})

	// Logging out and visiting /register should now lock registration and redirect to /login...
	client.Post("/logout", nil).AssertRedirect("/login").AssertGuest()
	client.Get("/register").AssertRedirect("/login")
	client.Get("/login").AssertOK().AssertInertia("Auth/Login")
}

func TestUsersCanSignInAndAccessProtectedRoutes(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.Get("/transfers").AssertRedirect("/login")
	client.Get("/files").AssertRedirect("/login")

	client.Post("/login", url.Values{
		"email":    {user.Email},
		"password": {"password"},
	}).AssertRedirect("/files").AssertAuthenticatedAs(&user)

	client.Get("/transfers").AssertOK().AssertInertia("Transfers/Index")
}

func TestRedirectsPreserveHTTPSBehindReverseProxy(t *testing.T) {
	client := tests.New(t)
	client.Create(factories.User)

	resp := client.WithoutRedirects().
		WithIP("127.0.0.1").
		WithHeader("X-Forwarded-Proto", "https").
		WithHeader("X-Forwarded-Host", "magneto.test").
		Get("/transfers")

	if got := resp.Header.Get("Location"); got != "https://magneto.test/login" {
		t.Fatalf("expected https redirect location, got %q", got)
	}
}

func TestPublicSignupReservesASingleOwnerSlot(t *testing.T) {
	client := tests.New(t)
	client.Post("/register", url.Values{
		"setup_code": {actions.SetupCode(client.Context(), false)},
		"name":       {"First"}, "email": {"owner@example.test"}, "password": {"test-password"}, "password_confirmation": {"test-password"},
	}).AssertAuthenticated()
	client.AssertDatabaseHas("users", db.Values{"email": "owner@example.test", "registration_owner": true})
	second := client.Create(factories.User)
	second.RegistrationOwner = new(true)
	if err := model.Save(client.Context(), &second); !db.IsUniqueViolation(err) {
		t.Fatalf("expected database to reject second signup owner, got %v", err)
	}
}

func TestOwnerCodeRequiredAndExpires(t *testing.T) {
	client := tests.New(t)
	form := url.Values{"name": {"Owner"}, "email": {"owner@example.test"}, "password": {"password123"}, "password_confirmation": {"password123"}}
	client.Post("/register", form).AssertInvalid("setup_code").AssertGuest()
	form.Set("setup_code", actions.SetupCode(client.Context(), false))
	client.Travel(21 * time.Minute)
	client.Post("/register", form).AssertInvalid("setup_code").AssertGuest()
	client.AssertDatabaseCount("users", 0)
}
