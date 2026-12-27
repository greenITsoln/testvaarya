package mail

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ses"
	"github.com/aws/aws-sdk-go-v2/service/ses/types"
)

// SES sends authentication mail through AWS SES. It does not fall back to another provider.
type SES struct {
	from   string
	client *ses.Client
}

func NewSES(ctx context.Context, region, from string) (*SES, error) {
	if region == "" || from == "" {
		return nil, errors.New("SES region and sender are required")
	}
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return nil, errors.New("SES configuration failed")
	}
	return &SES{from: from, client: ses.NewFromConfig(cfg)}, nil
}

func (s *SES) Send(ctx context.Context, msg Message) error {
	_, err := s.client.SendEmail(ctx, &ses.SendEmailInput{
		Source: aws.String(s.from),
		Destination: &types.Destination{
			ToAddresses: []string{msg.To},
		},
		Message: &types.Message{
			Subject: &types.Content{Data: aws.String(msg.Subject), Charset: aws.String("UTF-8")},
			Body: &types.Body{
				Text: &types.Content{Data: aws.String(msg.Text), Charset: aws.String("UTF-8")},
			},
		},
	})
	if err != nil {
		return errors.New("email delivery failed")
	}
	return nil
}
