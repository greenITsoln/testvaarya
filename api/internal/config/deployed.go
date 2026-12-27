package config

// IsDeployed reports whether runtime must follow staging or production restrictions.
func IsDeployed(appEnv string) bool {
	return appEnv == "staging" || appEnv == "production"
}