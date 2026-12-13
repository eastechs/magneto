package registrations

import (
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

type SetupOwner struct {
	SetupCode string `json:"setup_code"`
	Name      string `json:"name"`
	Email     string `json:"email" transform:"lowercase"`
	Password  string `json:"password"`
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
	if !actions.ValidSetupCode(r, form.SetupCode) {
		return web.Invalid("setup_code", "Invalid or expired setup code. Run owner:code on the server.")
	}

	user, err := actions.CreateOwner(r, form.Name, form.Email, form.Password)
	if err != nil {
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
