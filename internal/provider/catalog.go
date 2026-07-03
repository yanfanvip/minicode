package provider

// IsCustomProviderID reports whether id is a user-defined endpoint (custom/<slug>).
func IsCustomProviderID(id string) bool {
	return len(id) > 7 && id[:7] == "custom/"
}
