package templates

// formatOptionalError is a helper for displaying nullable error strings
func formatOptionalError(err *string) string {
	if err != nil {
		return *err
	}
	return ""
}
