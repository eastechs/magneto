package commands

import (
	"context"
	"errors"

	"go.laravel.com/console"
	"go.laravel.com/model"

	"app/actions"
	"app/models"
)

type SetupCode struct{}

func (*SetupCode) Name() string { return "owner:code" }
func (*SetupCode) Description() string {
	return "Print a short-lived code for first-run owner registration"
}
func (*SetupCode) Run(ctx context.Context, c *console.Console) error {
	count, err := model.Query[models.User]().Count(ctx)
	if err != nil {
		return err
	}
	if count != 0 {
		return errors.New("registration is closed")
	}
	code := actions.SetupCode(ctx, false)
	if code == "" {
		return errors.New("set APP_KEY with key:generate first")
	}
	c.Line(code)
	return nil
}
