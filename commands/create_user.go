package commands

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"strings"

	"go.laravel.com/console"
	"go.laravel.com/model"

	"app/actions"
	"app/models"
)

type CreateUser struct {
	PasswordStdin bool
	DisplayName   string
	Email         string
}

func (cmd *CreateUser) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.PasswordStdin, "password-stdin", false, "Read the owner password from standard input")
	flags.StringVar(&cmd.DisplayName, "name", "", "Display name for the owner")
	flags.StringVar(&cmd.Email, "email", "", "Email address for login")
}

func (*CreateUser) Name() string        { return "user:create" }
func (*CreateUser) Description() string { return "Create the first Magneto owner account" }

func (cmd *CreateUser) Run(ctx context.Context, c *console.Console) error {
	email := strings.ToLower(strings.TrimSpace(cmd.Email))
	name := strings.TrimSpace(cmd.DisplayName)
	count, err := model.Query[models.User]().Count(ctx)
	if err != nil {
		return err
	}
	if count != 0 {
		return errors.New("registration is closed")
	}
	if email == "" {
		return errors.New("provide --email")
	}
	if name == "" {
		name = strings.Split(email, "@")[0]
	}
	var password string
	if cmd.PasswordStdin {
		data, readErr := io.ReadAll(io.LimitReader(os.Stdin, 75))
		if readErr != nil {
			return readErr
		}
		password = strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	} else {
		password, err = c.Secret(ctx, "Choose a password", console.Required())
	}
	if err != nil {
		return err
	}
	if len(password) < 8 || len(password) > 72 {
		return errors.New("password must be 8 to 72 bytes")
	}
	if _, err := actions.CreateOwner(ctx, name, email, password); err != nil {
		return err
	}
	c.Success("Created Magneto owner.")
	return nil
}
