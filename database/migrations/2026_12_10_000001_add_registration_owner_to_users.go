package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addRegistrationOwnerToUsers(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.Boolean("registration_owner").Nullable()
		table.Unique("registration_owner")
	})
}
