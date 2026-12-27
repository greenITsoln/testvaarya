package mail

import (
	"context"
	"errors"

	"varyaa/api/internal/config"
)

// Open selects the email adapter. Production SES never falls back to a local provider.
func Open(ctx context.Context, cfg config.Config) (Sender, error) {
	switch cfg.EmailProvider {
	case "memory":
		if config.IsDeployed(cfg.AppEnv) {
			return nil, errors.New("deployed environments must use ses email")
		}
		return NewMemory(), nil
	case "mailpit":
		if config.IsDeployed(cfg.AppEnv) {
			return nil, errors.New("deployed environments must use ses email")
		}
		return NewSMTP(cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPFrom), nil
	case "ses":
		if !config.IsDeployed(cfg.AppEnv) {
			return nil, errors.New("SES is only available in staging or production")
		}
		return NewSES(ctx, cfg.AWSRegion, cfg.SESFrom)
	default:
		return nil, errors.New("EMAIL_PROVIDER is invalid")
	}
}
