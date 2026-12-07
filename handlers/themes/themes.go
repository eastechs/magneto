package themes

import (
	"fmt"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
)

var allowedThemes = map[string]string{
	"sky":     "Sky",
	"cyan":    "Cyan",
	"teal":    "Teal",
	"emerald": "Emerald",
	"indigo":  "Indigo",
	"violet":  "Violet",
	"pink":    "Pink",
	"rose":    "Rose",
	"amber":   "Amber",
	"orange":  "Orange",
}

type UpdateTheme struct {
	Theme string `json:"theme"`
}

func (f *UpdateTheme) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Theme, rule.Required, rule.Max(32)),
	)
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[UpdateTheme]()
	if err != nil {
		return web.Fail(err)
	}

	key := strings.ToLower(strings.TrimSpace(form.Theme))
	label, ok := allowedThemes[key]
	if !ok {
		return web.Invalid("theme", "Choose a supported Tailwind color theme.")
	}

	user := models.CurrentUser(r)
	user.Theme = key
	if err := model.Save(r, user); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Accent theme set to %s.", label))

	return web.RedirectRoute("settings.show")
}
