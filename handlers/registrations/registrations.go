package registrations

import (
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
)

type SetupOwner struct {
	Name     string `json:"name"`
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
}

func (f *SetupOwner) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
		rule.Field(&f.Email, rule.Required, rule.Email, model.Unique[models.User]()),
		rule.Field(&f.Password, rule.Required, rule.Min(8), hash.Password, rule.Confirmed),
	)
}

func Create(r *web.Request) *web.Response {
	count, err := model.Query[models.User]().Count(r)
	if err != nil {
		return web.Fail(err)
	}
	if count > 0 {
		inertia.Flash(r, "toast", "Owner account already exists. Please sign in.")
		return web.RedirectRoute("login")
	}

	return inertia.Render("Auth/Register")
}

func Store(r *web.Request) *web.Response {
	count, err := model.Query[models.User]().Count(r)
	if err != nil {
		return web.Fail(err)
	}
	if count > 0 {
		inertia.Flash(r, "toast", "Registration is closed on this single-user instance.")
		return web.RedirectRoute("login")
	}

	form, err := r.Validate[SetupOwner]()
	if err != nil {
		return web.Fail(err)
	}

	hashed, err := hash.Make(r, form.Password)
	if err != nil {
		return web.Fail(err)
	}

	now := date.Now(r)
	owner := true
	user := models.User{
		RegistrationOwner: &owner,
		Name:              form.Name,
		Email:             form.Email,
		EmailVerifiedAt:   &now,
		Password:          hashed,
		Theme:             "orange",
		TrashEnabled:      true,
		DiskDisplayFormat: "simple",
		DiskDisplayType:   "free",
		NotifyOnComplete:  true,
	}
	if err := model.Create(r, &user); err != nil {
		if db.IsUniqueViolation(err) {
			return web.RedirectRoute("login")
		}
		return web.Fail(err)
	}

	if err := auth.Login(r, &user, true); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Welcome to Magneto! Your owner account is ready.")

	return web.RedirectRoute("dashboard")
}
