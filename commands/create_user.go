package commands

import (
	"context"
	"fmt"
	"strings"

	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"app/models"
)

type CreateUser struct {
	DisplayName string `flag:"name" help:"Display name for the account"`
	Email       string `flag:"email" help:"Email address for login"`
	Password    string `flag:"password" help:"Account password (min 8 characters)"`
}

func (*CreateUser) Name() string        { return "user:create" }
func (*CreateUser) Description() string { return "Create a Magneto user account" }

func (cmd *CreateUser) Run(ctx context.Context, c *console.Console) error {
	email := strings.ToLower(strings.TrimSpace(cmd.Email))
	name := strings.TrimSpace(cmd.DisplayName)
	password := cmd.Password

	if email == "" || len(password) < 8 {
		return fmt.Errorf("provide --email and --password (at least 8 characters)")
	}
	if name == "" {
		name = strings.Split(email, "@")[0]
	}

	hashed, err := hash.Make(ctx, password)
	if err != nil {
		return err
	}

	now := date.Now(ctx)
	user := models.User{
		Name:            name,
		Email:           email,
		EmailVerifiedAt: &now,
		Password:        hashed,
	}
	if err := model.Create(ctx, &user); err != nil {
		return err
	}

	c.Line(fmt.Sprintf("Created user %s (%s)", user.Name, user.Email))

	return nil
}
