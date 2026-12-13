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
	{Name: "2026_12_10_000001_add_registration_owner_to_users", Run: addRegistrationOwnerToUsers},
	{Name: "2026_12_10_000002_create_quarantine_entries", Run: createQuarantineEntries},
	{Name: "2026_12_10_000003_isolate_quarantined_transfers", NoTransaction: true, Run: isolateQuarantinedTransfers},
	{Name: "2026_12_12_000001_file_versions", Run: fileVersions},
}
