package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

var Transfer = factory.New(func(fake *factory.Faker) models.Transfer {
	return models.Transfer{
		Name:        fake.Words(3),
		SourceType:  models.SourceURL,
		Source:      "https://example.com/archive.zip",
		Status:      models.TransferCompleted,
		Progress:    100,
		AutoExtract: true,
		ScanStatus:  models.ScanSkipped,
	}
})
