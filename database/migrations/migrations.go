package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000002_create_jobs_table", Run: createJobsTable},
	{Name: "2026_12_04_000001_create_transfers_table", Run: createTransfersTable},
	{Name: "2026_12_04_000002_add_magneto_power_features", Run: addMagnetoPowerFeatures},
	{Name: "2026_12_06_000001_add_rss_and_media_support", Run: addRSSAndMediaSupport},
	{Name: "2026_12_06_000002_add_theme_to_users", Run: addThemeToUsers},
	{Name: "2026_12_07_000001_add_trash_preferences_and_webhooks", Run: addTrashPreferencesAndWebhooks},
}
