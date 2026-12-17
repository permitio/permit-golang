package config

import "time"

// Default Builder consts
const (
	// Deprecated: v2 has no constant for it: the default of permit.WithAPIURL of v2 is the same
	// URL. See https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-4.
	DefaultApiUrl = "https://api.permit.io"
	// Deprecated: v2 has no debug switch: use permit.WithLogger of v2, with a handler at
	// slog.LevelDebug. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-logging-2.
	DefaultDebugMode = false
	// Deprecated: v2 has no constant for it: the default of permit.WithPDPURL of v2 is the same
	// URL. See https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-5.
	DefaultPdpUrl = "http://localhost:7766"
	// Deprecated: not exposed in v2, which sends every decision to the PDP: run a PDP container,
	// and give its URL to permit.WithPDPURL of v2. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-13.
	DefaultOpaUrl = "http://localhost:8181"

	// Deprecated: v2 has no constant for it: the default of permit.WithTimeout of v2 is 30 seconds
	// for a whole call. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-client-8.
	DefaultTimeout = time.Second * 5
	// Deprecated: v2 has no constant for it: give the timeout to permit.WithWaitForSync of v2. See
	// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-facts-5.
	DefaultFactsSyncTimeout = 10 * time.Second
)
