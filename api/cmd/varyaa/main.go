package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"varyaa/api"
	"varyaa/api/internal/auth"
	"varyaa/api/internal/campaign"
	"varyaa/api/internal/catalogue"
	"varyaa/api/internal/company"
	"varyaa/api/internal/config"
	"varyaa/api/internal/db"
	"varyaa/api/internal/files"
	"varyaa/api/internal/finance"
	"varyaa/api/internal/mail"
	"varyaa/api/internal/participation"
	"varyaa/api/internal/payment"
	"varyaa/api/internal/platform"
	"varyaa/api/internal/recipient"
	"varyaa/api/internal/reporting"
	"varyaa/api/internal/selection"
	"varyaa/api/internal/support"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{ReplaceAttr: platform.ReplaceAttr}))
	cfg, err := config.Load()
	if err != nil {
		logger.Error("configuration invalid", "err", err.Error())
		os.Exit(1)
	}
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "migrate":
			if err := cfg.ValidateMigrate(); err != nil {
				logger.Error("migration configuration invalid", "err", err.Error())
				os.Exit(1)
			}
			os.Exit(runMigrate(logger, cfg, os.Args[2:]))
		case "preflight":
			os.Exit(runPreflight(logger, cfg))
		case "admin-bootstrap":
			os.Exit(runBootstrap(logger, cfg))
		case "seed":
			os.Exit(runSeed(logger, cfg))
		case "close-deadlines":
			os.Exit(runClose(logger, cfg))
		default:
			logger.Error("unknown command")
			os.Exit(2)
		}
	}
	if err := cfg.ValidateRuntime(); err != nil {
		logger.Error("runtime configuration invalid", "err", err.Error())
		os.Exit(1)
	}
	os.Exit(runServe(logger, cfg))
}

func runPreflight(logger *slog.Logger, cfg config.Config) int {
	if err := cfg.ValidateRuntime(); err != nil {
		logger.Error("preflight failed", "err", err.Error())
		return 1
	}
	logger.Info("preflight ok",
		"appEnv", cfg.AppEnv,
		"webOrigin", cfg.WebOrigin,
		"publicApiOrigin", cfg.PublicAPIOrigin,
		"trustedOriginCount", len(cfg.TrustedWebOrigins),
		"emailProvider", cfg.EmailProvider,
		"paymentProvider", cfg.PaymentProvider,
		"paymentMode", cfg.PaymentMode,
		"razorpayNetwork", cfg.RazorpayNetwork,
	)
	return 0
}

func runMigrate(logger *slog.Logger, cfg config.Config, args []string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("database unavailable", "err", err.Error())
		return 1
	}
	defer pool.Close()
	if len(args) > 0 && args[0] == "status" {
		applied, err := db.Status(ctx, pool)
		if err != nil {
			logger.Error("migration status failed", "err", platform.RedactString(err.Error()))
			return 1
		}
		if len(applied) == 0 {
			fmt.Println("no migrations applied")
			return 0
		}
		for _, row := range applied {
			fmt.Printf("%03d %s\n", row.Version, row.Name)
		}
		return 0
	}
	if len(args) > 0 {
		logger.Error("unknown migrate command")
		return 2
	}
	if err := db.ApplyEmbedded(ctx, pool); err != nil {
		logger.Error("migration failed", "err", platform.RedactString(err.Error()))
		return 1
	}
	logger.Info("migrations applied")
	return 0
}

func runBootstrap(logger *slog.Logger, cfg config.Config) int {
	if !config.IsDeployed(cfg.AppEnv) && cfg.AppEnv != "development" {
		logger.Error("admin bootstrap is refused for this APP_ENV")
		return 2
	}
	if config.IsDeployed(cfg.AppEnv) {
		if err := cfg.ValidateRuntime(); err != nil {
			logger.Error("runtime configuration invalid", "err", err.Error())
			return 1
		}
		if strings.TrimSpace(os.Getenv("ADMIN_BOOTSTRAP_CONFIRM")) != "yes" {
			logger.Error("set ADMIN_BOOTSTRAP_CONFIRM=yes before bootstrapping admin on a deployed environment")
			return 2
		}
	}
	email := os.Getenv("ADMIN_EMAIL")
	password := os.Getenv("ADMIN_BOOTSTRAP_PASSWORD")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("database unavailable", "err", err.Error())
		return 1
	}
	defer pool.Close()
	sender, err := mail.Open(ctx, cfg)
	if err != nil {
		logger.Error("email provider rejected", "err", err.Error())
		return 1
	}
	authSvc, err := auth.NewService(pool, auth.Options{
		Pepper: cfg.OTPPepper, SessionSecret: cfg.SessionSecret, TOTPKey: cfg.TOTPKey, Sender: sender,
	})
	if err != nil {
		logger.Error("authentication configuration invalid", "err", err.Error())
		return 1
	}
	otpauthURL, codes, err := authSvc.BootstrapAdmin(ctx, email, password, "Varyaa Admin")
	if err != nil {
		if errors.Is(err, platform.ErrConflict) {
			logger.Info("admin bootstrap skipped: administrator already exists")
			return 0
		}
		logger.Error("admin bootstrap failed", "err", platform.RedactString(err.Error()))
		return 1
	}
	fmt.Println("Admin account created. Store these enrolment values now. They are not shown again.")
	fmt.Println(otpauthURL)
	for _, code := range codes {
		fmt.Println(code)
	}
	return 0
}

func runSeed(logger *slog.Logger, cfg config.Config) int {
	if config.IsDeployed(cfg.AppEnv) {
		logger.Error("catalogue seed is refused in staging and production")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("database unavailable", "err", err.Error())
		return 1
	}
	defer pool.Close()
	if err := catalogue.Seed(ctx, pool, cfg.AppEnv); err != nil {
		logger.Error("seed failed", "err", err.Error())
		return 1
	}
	if err := finance.InstallLocalFixture(ctx, pool, cfg.AppEnv); err != nil {
		logger.Error("local pricing fixture refused", "err", err.Error())
		return 1
	}
	logger.Info("catalogue seed completed")
	return 0
}

func newCompany(pool *pgxpool.Pool, authn *auth.Service, fileRoot string) (*company.Service, files.Store, error) {
	policy := catalogue.Policy{Pins: catalogue.Pins{Pool: pool}}
	disk, err := files.NewDisk(fileRoot)
	if err != nil {
		return nil, nil, err
	}
	return company.New(pool, authn, disk, policy, 2_000_000), disk, nil
}

func runClose(logger *slog.Logger, cfg config.Config) int {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("database unavailable", "err", err.Error())
		return 1
	}
	defer pool.Close()
	changes := participation.New(pool, finance.New(pool, campaign.New(pool, nil, nil, nil), nil, cfg.WebOrigin, cfg.AppEnv, []byte(cfg.SessionSecret), nil), nil, nil)
	results, err := changes.CloseDue(ctx)
	if err != nil {
		logger.Error("deadline closure failed", "err", platform.RedactString(err.Error()))
		return 1
	}
	logger.Info("selection deadlines evaluated", "campaigns", len(results))
	return 0
}

func runServe(logger *slog.Logger, cfg config.Config) int {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("database unavailable", "err", err.Error())
		return 1
	}
	defer pool.Close()
	sources, err := db.LoadEmbedded()
	if err != nil {
		logger.Error("migrations unreadable", "err", err.Error())
		return 1
	}
	if err := db.VerifyCompatible(ctx, pool, sources); err != nil {
		logger.Error("database schema is not current", "err", err.Error())
		return 1
	}
	sender, err := mail.Open(context.Background(), cfg)
	if err != nil {
		logger.Error("email provider rejected", "err", err.Error())
		return 1
	}
	authSvc, err := auth.NewService(pool, auth.Options{
		Pepper:        cfg.OTPPepper,
		SessionSecret: cfg.SessionSecret,
		TOTPKey:       cfg.TOTPKey,
		Sender:        sender,
	})
	if err != nil {
		logger.Error("authentication configuration invalid", "err", err.Error())
		return 1
	}
	companySvc, blobs, err := newCompany(pool, authSvc, cfg.FileRoot)
	if err != nil {
		logger.Error("file storage unavailable", "err", err.Error())
		return 1
	}
	drafts := campaign.New(pool, catalogue.Policy{Pins: catalogue.Pins{Pool: pool}}, blobs, nil)
	provider, err := payment.Open(cfg)
	if err != nil {
		logger.Error("payment provider rejected", "err", err.Error())
		return 1
	}
	quotes := finance.New(pool, drafts, authSvc, cfg.WebOrigin, cfg.AppEnv, []byte(cfg.SessionSecret), nil)
	quotes.SetFileStore(blobs)
	payments := payment.New(pool, provider, cfg.AppEnv, cfg.PaymentMode, nil)
	quotes.SetPaymentGate(payments)
	changes := participation.New(pool, quotes, authSvc, nil)
	authSvc.UseRecipientGate(changes)
	catalogueSvc := catalogue.New(pool, blobs)
	choices := selection.New(pool, nil, blobs)
	catalogueSvc.SetStockHook(choices.FlagUnavailable)
	srv := api.NewServer(api.ServerDeps{
		Addr:           cfg.Addr(),
		WebOrigin:      cfg.WebOrigin,
		BrowserOrigins: api.NewBrowserOrigins(cfg.TrustedWebOrigins),
		DB:            pool,
		Logger:        logger,
		Limiter:       api.NewLimiter(600, time.Minute),
		Auth:          authSvc,
		Company:       companySvc,
		Catalogue:     catalogueSvc,
		Recipients:    recipient.New(pool, catalogue.Policy{Pins: catalogue.Pins{Pool: pool}}, recipient.DefaultLimits()),
		Campaigns:     drafts,
		Finance:       quotes,
		Payments:      payments,
		Participation: changes,
		Selection:     choices,
		Reporting:     reporting.New(pool, quotes, nil),
		Support:       support.New(pool, blobs, nil),
		SecureCookies: config.IsDeployed(cfg.AppEnv),
	})
	errCh := make(chan error, 1)
	go func() {
		logger.Info("api listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errCh:
		if err != nil {
			logger.Error("server stopped", "err", platform.RedactString(err.Error()))
			return 1
		}
	case <-sigCh:
	}
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	if err := api.ShutdownGracefully(shutdownCtx, srv); err != nil {
		logger.Error("shutdown", "err", platform.RedactString(err.Error()))
		return 1
	}
	logger.Info("api stopped")
	return 0
}
