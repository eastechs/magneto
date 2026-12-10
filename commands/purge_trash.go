package commands

import (
	"context"
	"fmt"

	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/model"

	"app/models"
	"app/services"
)

type PurgeTrash struct{}

func (*PurgeTrash) Name() string { return "trash:purge" }
func (*PurgeTrash) Description() string {
	return "Permanently delete trash items older than their 14-day retention window"
}

func (*PurgeTrash) Run(ctx context.Context, c *console.Console) error {
	now := date.Now(ctx)
	items, err := model.Query[models.TrashItem]().Get(ctx)
	if err != nil {
		return err
	}

	svc := services.From(ctx)
	purged := 0
	for i := range items {
		item := &items[i]
		if item.ExpiresAt.After(now) {
			continue
		}
		if err := svc.Vault.DeleteFromTrash(item.TrashKey); err != nil {
			return err
		}
		if err := model.Delete(ctx, item); err != nil {
			return err
		}
		purged++
	}

	c.Line(fmt.Sprintf("Purged %d expired trash item(s).", purged))
	return nil
}
