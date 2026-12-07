package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

var User = factory.New(func(fake *factory.Faker) models.User {
	return models.User{
		Name:              fake.Name(),
		Email:             fake.Unique().Email(),
		EmailVerifiedAt:   new(fake.Now()),
		Password:          fake.Password(),
		Theme:             "orange",
		TrashEnabled:      true,
		DiskDisplayFormat: "simple",
		DiskDisplayType:   "free",
		NotifyOnComplete:  true,
	}
})

func Unverified(_ *factory.Faker, user *models.User) {
	user.EmailVerifiedAt = nil
}
