package auth

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"varyaa/api/internal/mail"
	"varyaa/api/internal/platform"
)

const (
	PurposeRegister  = "register"
	PurposeCompany   = "company_login"
	PurposeRecipient = "recipient_login"
	PurposeSensitive = "sensitive"

	policyVersion       = "2026-12-26"
	otpTTL              = 10 * time.Minute
	resendWait          = 60 * time.Second
	sendWindow          = 15 * time.Minute
	emailSendLimit      = 5
	ipSendLimit         = 20
	maxAttempts         = 5
	companyIdle         = 14 * 24 * time.Hour
	companyShortSession = 12 * time.Hour
	adminSession        = 24 * time.Hour
	freshWindow         = 10 * time.Minute
	adminChallengeTTL   = 5 * time.Minute
	trackingSession     = 24 * time.Hour

	NoCampaignMessage = "No campaign exists for this email."
	pendingMessage    = "If this address can continue, a code is on its way."
)

// Sender delivers authentication email without logging the code.
type Sender interface {
	Send(ctx context.Context, msg mail.Message) error
}

// RecipientAccess is the post-verification eligibility result.
type RecipientAccess struct {
	Eligible      bool
	CampaignRef   string
	Deadline      time.Time
	SelectionOpen bool
}

// RecipientGate resolves eligibility after the mailbox is verified.
type RecipientGate interface {
	Lookup(ctx context.Context, email string) (RecipientAccess, error)
}

// ContactConfirmer marks a corrected campaign email after the new mailbox proves the code.
type ContactConfirmer interface {
	ConfirmContact(ctx context.Context, email string) error
}

// ClosedGate reports no eligible campaign. Later phases supply a real gate.
type ClosedGate struct{}

func (ClosedGate) Lookup(context.Context, string) (RecipientAccess, error) {
	return RecipientAccess{}, nil
}

// Options configures the authentication service.
type Options struct {
	Pepper        string
	SessionSecret string
	TOTPKey       []byte
	Sender        Sender
	Gate          RecipientGate
	Clock         func() time.Time
}

// Service is the authentication use-case layer.
type Service struct {
	repo          *repo
	pepper        string
	sessionSecret string
	totpKey       []byte
	sender        Sender
	gate          RecipientGate
	clock         func() time.Time
	dummyPassword string
	restoreMu     sync.Mutex
	restoreIn     map[string]*restoreCall
}

type restoreCall struct {
	done   chan struct{}
	result SessionResult
	err    error
}

func NewService(pool *pgxpool.Pool, opts Options) (*Service, error) {
	if len(opts.Pepper) < 32 || len(opts.SessionSecret) < 32 || len(opts.TOTPKey) != 32 || opts.Sender == nil {
		return nil, errors.New("authentication configuration is incomplete")
	}
	dummy, err := hashPassword("dummy-password-not-used-000")
	if err != nil {
		return nil, err
	}
	gate := opts.Gate
	if gate == nil {
		gate = ClosedGate{}
	}
	clock := opts.Clock
	if clock == nil {
		clock = time.Now
	}
	return &Service{
		repo:          &repo{pool: pool},
		pepper:        opts.Pepper,
		sessionSecret: opts.SessionSecret,
		totpKey:       opts.TOTPKey,
		sender:        opts.Sender,
		gate:          gate,
		clock:         clock,
		dummyPassword: dummy,
		restoreIn:     map[string]*restoreCall{},
	}, nil
}

// UseRecipientGate replaces the eligibility lookup. Tests use this for fixtures.
func (s *Service) UseRecipientGate(gate RecipientGate) {
	if gate != nil {
		s.gate = gate
	}
}

// Registration is the company sign-up payload. GSTIN is not accepted here.
type Registration struct {
	LegalName   string
	DisplayName string
	HRName      string
	WorkEmail   string
	Phone       string
	Website     string
	Designation string
	CompanySize string
	Consent     bool
}

// Pending is the generic OTP dispatch result.
type Pending struct {
	Message           string
	ResendAvailableAt time.Time
}

// CompanyView is a membership the caller may use.
type CompanyView struct {
	ID          string `json:"id"`
	LegalName   string `json:"legalName"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
}

// UserView is the signed-in person.
type UserView struct {
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
}

// SessionResult is a newly issued session. RawToken is placed only in an HttpOnly cookie.
type SessionResult struct {
	RawToken      string
	CSRFToken     string
	ExpiresAt     time.Time
	Audience      string
	KeepSignedIn  bool
	SelectionOpen bool
	CampaignRef   string
	User          UserView
	Companies     []CompanyView
}

// Failure is a safe authentication error code.
type Failure struct {
	Code    string
	Message string
	RetryAt time.Time
}

func (f *Failure) Error() string { return f.Code }

func (s *Service) now() time.Time { return s.clock().UTC() }

// BeginRegistration validates consent and sends a registration code without creating the company.
func (s *Service) BeginRegistration(ctx context.Context, in Registration, ip string) (Pending, error) {
	if err := validateRegistration(in); err != nil {
		return Pending{}, err
	}
	email := normalizeEmail(in.WorkEmail)
	display := strings.TrimSpace(in.DisplayName)
	if display == "" {
		display = strings.TrimSpace(in.LegalName)
	}
	payload, err := json.Marshal(registrationInsert{
		Email:       email,
		HRName:      strings.TrimSpace(in.HRName),
		Phone:       strings.TrimSpace(in.Phone),
		Designation: strings.TrimSpace(in.Designation),
		LegalName:   strings.TrimSpace(in.LegalName),
		DisplayName: display,
		Website:     strings.TrimSpace(in.Website),
		CompanySize: strings.TrimSpace(in.CompanySize),
	})
	if err != nil {
		return Pending{}, err
	}
	_, _, _, _, exists, err := s.repo.userByEmail(ctx, s.repo.pool, email)
	if err != nil {
		return Pending{}, err
	}
	return s.dispatch(ctx, PurposeRegister, email, ip, payload, !exists)
}

// CompleteRegistration consumes a registration code and creates the company records once.
func (s *Service) CompleteRegistration(ctx context.Context, email, code, ip, requestID string, previousCookie string) (SessionResult, error) {
	email = normalizeEmail(email)
	var payload []byte
	err := s.repo.withTx(ctx, func(tx rowQuery) error {
		body, err := s.consume(ctx, tx, PurposeRegister, email, code)
		if err != nil {
			return err
		}
		payload = body
		return nil
	})
	if err != nil {
		return SessionResult{}, err
	}
	var in registrationInsert
	if err := json.Unmarshal(payload, &in); err != nil {
		return SessionResult{}, err
	}
	in.RequestID = requestID
	var result SessionResult
	err = s.repo.withTx(ctx, func(tx rowQuery) error {
		userID, _, err := s.repo.insertRegistration(ctx, tx, in, s.now())
		if err != nil {
			return err
		}
		result, err = s.issue(ctx, tx, userID, in.Email, in.HRName, "company", true, false, "", previousCookie)
		return err
	})
	if err != nil {
		return SessionResult{}, err
	}
	result.Companies, err = s.companies(ctx, result.User.Email)
	return result, err
}

// BeginCompanyOTP sends a code only when the mailbox has a company membership.
func (s *Service) BeginCompanyOTP(ctx context.Context, email, ip string) (Pending, error) {
	email = normalizeEmail(email)
	if !validEmail(email) {
		return Pending{}, &platform.ValidationError{Fields: map[string]string{"workEmail": "Enter a valid work email."}}
	}
	deliver := false
	userID, _, _, _, exists, err := s.repo.userByEmail(ctx, s.repo.pool, email)
	if err != nil {
		return Pending{}, err
	}
	if exists {
		deliver, err = s.repo.companyLoginCandidate(ctx, s.repo.pool, userID)
		if err != nil {
			return Pending{}, err
		}
	}
	return s.dispatch(ctx, PurposeCompany, email, ip, []byte("{}"), deliver)
}

// CompleteCompanyOTP opens a company session after the code is accepted.
func (s *Service) CompleteCompanyOTP(ctx context.Context, email, code, ip, requestID, previousCookie string, keep *bool) (SessionResult, error) {
	email = normalizeEmail(email)
	keepSignedIn := true
	if keep != nil {
		keepSignedIn = *keep
	}
	var result SessionResult
	err := s.repo.withTx(ctx, func(tx rowQuery) error {
		if _, err := s.consume(ctx, tx, PurposeCompany, email, code); err != nil {
			return err
		}
		userID, display, _, _, exists, err := s.repo.userByEmail(ctx, tx, email)
		if err != nil || !exists {
			return &Failure{Code: "otp_invalid", Message: "That code is not valid."}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE memberships SET status = 'active'
			WHERE user_id = $1::uuid AND status = 'pending' AND role IN ('owner', 'hr_manager', 'viewer')
		`, userID); err != nil {
			return err
		}
		ok, err := s.repo.companyMembership(ctx, tx, userID)
		if err != nil {
			return err
		}
		if !ok {
			return platform.ErrForbidden
		}
		result, err = s.issue(ctx, tx, userID, email, display, "company", keepSignedIn, false, "", previousCookie)
		if err != nil {
			return err
		}
		return insertAudit(ctx, tx, userID, "", "auth.login", "session", result.Audience, requestID, map[string]any{"audience": "company"})
	})
	if err != nil {
		return SessionResult{}, err
	}
	result.Companies, err = s.companies(ctx, email)
	return result, err
}

// BeginRecipientOTP sends a code before any campaign lookup.
func (s *Service) BeginRecipientOTP(ctx context.Context, email, ip string) (Pending, error) {
	email = normalizeEmail(email)
	if !validEmail(email) {
		return Pending{}, &platform.ValidationError{Fields: map[string]string{"workEmail": "Enter a valid work email."}}
	}
	return s.dispatch(ctx, PurposeRecipient, email, ip, []byte("{}"), true)
}

// RecipientOutcome is either a session or the no-campaign message.
type RecipientOutcome struct {
	Session    *SessionResult
	NoCampaign bool
}

// CompleteRecipientOTP verifies the mailbox and only then resolves eligibility.
func (s *Service) CompleteRecipientOTP(ctx context.Context, email, code, previousCookie string) (RecipientOutcome, error) {
	email = normalizeEmail(email)
	err := s.repo.withTx(ctx, func(tx rowQuery) error {
		_, err := s.consume(ctx, tx, PurposeRecipient, email, code)
		return err
	})
	if err != nil {
		return RecipientOutcome{}, err
	}
	if confirmer, ok := s.gate.(ContactConfirmer); ok {
		if err := confirmer.ConfirmContact(ctx, email); err != nil {
			return RecipientOutcome{}, err
		}
	}
	access, err := s.gate.Lookup(ctx, email)
	if err != nil {
		return RecipientOutcome{}, err
	}
	if !access.Eligible {
		return RecipientOutcome{NoCampaign: true}, nil
	}
	now := s.now()
	selection := access.SelectionOpen && access.Deadline.After(now)
	expires := access.Deadline
	if !expires.After(now) {
		expires = now.Add(trackingSession)
		selection = false
	}
	var result SessionResult
	err = s.repo.withTx(ctx, func(tx rowQuery) error {
		userID, display, _, _, exists, err := s.repo.userByEmail(ctx, tx, email)
		if err != nil {
			return err
		}
		if !exists {
			err = tx.QueryRow(ctx, `
				INSERT INTO users (email, display_name, platform_role) VALUES ($1, $2, 'none') RETURNING id::text
			`, email, email).Scan(&userID)
			if err != nil {
				return mapErr(err)
			}
			display = email
		}
		result, err = s.issue(ctx, tx, userID, email, display, "recipient", false, selection, access.CampaignRef, previousCookie)
		if err != nil {
			return err
		}
		result.ExpiresAt = expires
		_, err = tx.Exec(ctx, `UPDATE sessions SET expires_at = $2, selection_open = $3, campaign_ref = $4 WHERE token_hash = $1`, sessionHash(s.sessionSecret, result.RawToken), expires, selection, access.CampaignRef)
		return err
	})
	if err != nil {
		return RecipientOutcome{}, err
	}
	result.SelectionOpen = selection
	result.CampaignRef = access.CampaignRef
	return RecipientOutcome{Session: &result}, nil
}

// BeginSensitiveOTP sends a fresh code for a signed-in company user.
func (s *Service) BeginSensitiveOTP(ctx context.Context, rawCookie, ip string) (Pending, error) {
	row, err := s.current(ctx, rawCookie)
	if err != nil {
		return Pending{}, err
	}
	if row.Audience != "company" {
		return Pending{}, platform.ErrForbidden
	}
	return s.dispatch(ctx, PurposeSensitive, normalizeEmail(row.Email), ip, []byte("{}"), true)
}

// CompleteSensitiveOTP marks the session as recently verified.
func (s *Service) CompleteSensitiveOTP(ctx context.Context, rawCookie, code string) (time.Time, error) {
	row, err := s.current(ctx, rawCookie)
	if err != nil {
		return time.Time{}, err
	}
	until := s.now().Add(freshWindow)
	err = s.repo.withTx(ctx, func(tx rowQuery) error {
		if _, err := s.consume(ctx, tx, PurposeSensitive, normalizeEmail(row.Email), code); err != nil {
			return err
		}
		return s.repo.setFresh(ctx, tx, row.ID, until)
	})
	return until, err
}

// RequireFresh reports whether a sensitive action may proceed.
func (s *Service) RequireFresh(ctx context.Context, rawCookie string) error {
	row, err := s.current(ctx, rawCookie)
	if err != nil {
		return err
	}
	if row.FreshUntil == nil || !row.FreshUntil.After(s.now()) {
		return &Failure{Code: "fresh_otp_required", Message: "Verify a new code before this change."}
	}
	return nil
}

// Restore loads a session and slides company inactivity when allowed.
// The CSRF token issued at sign-in is returned unchanged. A reload may request
// the session more than once; those responses stay interchangeable.
func (s *Service) Restore(ctx context.Context, rawCookie string) (SessionResult, error) {
	row, err := s.current(ctx, rawCookie)
	if err != nil {
		return SessionResult{}, err
	}
	s.restoreMu.Lock()
	if call, ok := s.restoreIn[row.ID]; ok {
		s.restoreMu.Unlock()
		select {
		case <-call.done:
			return call.result, call.err
		case <-ctx.Done():
			return SessionResult{}, ctx.Err()
		}
	}
	call := &restoreCall{done: make(chan struct{})}
	s.restoreIn[row.ID] = call
	s.restoreMu.Unlock()
	call.result, call.err = s.issueRestoredCSRF(ctx, row, rawCookie)
	close(call.done)
	s.restoreMu.Lock()
	delete(s.restoreIn, row.ID)
	s.restoreMu.Unlock()
	return call.result, call.err
}

func (s *Service) issueRestoredCSRF(ctx context.Context, row sessionRow, rawCookie string) (SessionResult, error) {
	var token string
	err := s.repo.withTx(ctx, func(tx rowQuery) error {
		var hash string
		var sealed []byte
		err := tx.QueryRow(ctx, `SELECT csrf_hash, csrf_sealed FROM sessions WHERE id = $1::uuid FOR UPDATE`, row.ID).Scan(&hash, &sealed)
		if err != nil {
			return err
		}
		if opened, err := openCSRF(s.sessionSecret, sealed); err == nil && csrfHash(opened) == hash {
			token = opened
			return nil
		}
		minted, err := randomToken()
		if err != nil {
			return err
		}
		sealed, err = sealCSRF(s.sessionSecret, minted)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE sessions SET csrf_hash = $2, csrf_sealed = $3 WHERE id = $1::uuid`, row.ID, csrfHash(minted), sealed); err != nil {
			return err
		}
		token = minted
		return nil
	})
	if err != nil {
		return SessionResult{}, err
	}
	var companies []membershipRow
	if row.Audience != "recipient" {
		companies, err = s.repo.listMemberships(ctx, s.repo.pool, row.UserID)
		if err != nil {
			return SessionResult{}, err
		}
	}
	return sessionFromRow(row, rawCookie, token, companies), nil
}

// Logout revokes the presented session.
func (s *Service) Logout(ctx context.Context, rawCookie, requestID string) error {
	row, err := s.current(ctx, rawCookie)
	if err != nil {
		return err
	}
	return s.repo.withTx(ctx, func(tx rowQuery) error {
		if err := s.repo.revokeID(ctx, tx, row.ID, s.now()); err != nil {
			return err
		}
		return insertAudit(ctx, tx, row.UserID, "", "auth.logout", "session", row.ID, requestID, map[string]any{"audience": row.Audience})
	})
}

// LogoutAll revokes every session for the signed-in user.
func (s *Service) LogoutAll(ctx context.Context, rawCookie, requestID string) error {
	row, err := s.current(ctx, rawCookie)
	if err != nil {
		return err
	}
	return s.repo.withTx(ctx, func(tx rowQuery) error {
		if err := s.repo.revokeUser(ctx, tx, row.UserID, s.now()); err != nil {
			return err
		}
		return insertAudit(ctx, tx, row.UserID, "", "auth.logout_all", "user", row.UserID, requestID, map[string]any{"audience": row.Audience})
	})
}

// CompaniesForSession lists memberships for the signed-in company user.
func (s *Service) CompaniesForSession(ctx context.Context, rawCookie string) ([]CompanyView, error) {
	row, err := s.current(ctx, rawCookie)
	if err != nil {
		return nil, err
	}
	if row.Audience != "company" && row.PlatformRole != "platform_admin" {
		return nil, platform.ErrForbidden
	}
	return s.companies(ctx, row.Email)
}

// CompanyForSession returns one company only when the caller is a member.
func (s *Service) CompanyForSession(ctx context.Context, rawCookie, companyID string) (CompanyView, error) {
	companies, err := s.CompaniesForSession(ctx, rawCookie)
	if err != nil {
		return CompanyView{}, err
	}
	for _, company := range companies {
		if company.ID == companyID {
			return company, nil
		}
	}
	return CompanyView{}, platform.ErrNotFound
}

// BootstrapAdmin creates the initial administrator and returns enrolment material once.
func (s *Service) BootstrapAdmin(ctx context.Context, email, password, display string) (string, []string, error) {
	email = normalizeEmail(email)
	if !validEmail(email) || len(password) < 12 || !hasLetterAndDigit(password) {
		return "", nil, &platform.ValidationError{Fields: map[string]string{"admin": "Email and a 12 character password with a letter and a number are required."}}
	}
	if display == "" {
		display = "Varyaa Admin"
	}
	_, _, _, _, exists, err := s.repo.userByEmail(ctx, s.repo.pool, email)
	if err != nil {
		return "", nil, err
	}
	if exists {
		return "", nil, platform.ErrConflict
	}
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      "Varyaa",
		AccountName: email,
		Period:      30,
		Digits:      otp.DigitsSix,
		Algorithm:   otp.AlgorithmSHA1,
		SecretSize:  20,
	})
	if err != nil {
		return "", nil, err
	}
	nonce, ciphertext, err := seal(s.totpKey, []byte(key.Secret()))
	if err != nil {
		return "", nil, err
	}
	passwordHash, err := hashPassword(password)
	if err != nil {
		return "", nil, err
	}
	plainCodes := make([]string, 0, 8)
	hashes := make([]string, 0, 8)
	for len(plainCodes) < 8 {
		code, err := recoveryCode()
		if err != nil {
			return "", nil, err
		}
		plainCodes = append(plainCodes, code)
		hashes = append(hashes, recoveryHash(s.pepper, code))
	}
	err = s.repo.withTx(ctx, func(tx rowQuery) error {
		userID, err := s.repo.insertAdmin(ctx, tx, email, display, passwordHash, nonce, ciphertext, hashes, s.now())
		if err != nil {
			return err
		}
		return insertAudit(ctx, tx, userID, "", "auth.admin_bootstrap", "user", userID, "bootstrap", map[string]any{"email": email})
	})
	if err != nil {
		return "", nil, err
	}
	return key.URL(), plainCodes, nil
}

// BeginAdminLogin checks the primary credential and opens a TOTP challenge.
func (s *Service) BeginAdminLogin(ctx context.Context, email, password, ip string) (string, error) {
	email = normalizeEmail(email)
	userID, _, role, encoded, exists, err := s.repo.userByEmail(ctx, s.repo.pool, email)
	if err != nil {
		return "", err
	}
	if !exists || role != "platform_admin" || encoded == "" || !verifyPassword(encoded, password) {
		_ = verifyPassword(s.dummyPassword, password)
		_ = s.repo.recordAttempt(ctx, s.repo.pool, email, ip, "admin_login", "suppressed", s.now())
		return "", &Failure{Code: "admin_rejected", Message: "Those credentials were not accepted."}
	}
	var challengeID string
	err = s.repo.withTx(ctx, func(tx rowQuery) error {
		var err error
		challengeID, err = s.repo.insertAdminChallenge(ctx, tx, userID, "totp", s.now().Add(adminChallengeTTL), s.now())
		return err
	})
	return challengeID, err
}

// CompleteAdminTOTP accepts a current authenticator code once.
func (s *Service) CompleteAdminTOTP(ctx context.Context, challengeID, code, requestID, previousCookie string) (SessionResult, error) {
	return s.finishAdmin(ctx, challengeID, code, requestID, previousCookie, false)
}

// BeginRecovery checks the password and a recovery code, then rotates the authenticator secret.
func (s *Service) BeginRecovery(ctx context.Context, email, password, recovery, ip string) (string, string, error) {
	email = normalizeEmail(email)
	userID, display, role, encoded, exists, err := s.repo.userByEmail(ctx, s.repo.pool, email)
	if err != nil {
		return "", "", err
	}
	if !exists || role != "platform_admin" || !verifyPassword(encoded, password) {
		_ = verifyPassword(s.dummyPassword, password)
		return "", "", &Failure{Code: "admin_rejected", Message: "Those credentials were not accepted."}
	}
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer: "Varyaa", AccountName: email, Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1, SecretSize: 20,
	})
	if err != nil {
		return "", "", err
	}
	nonce, ciphertext, err := seal(s.totpKey, []byte(key.Secret()))
	if err != nil {
		return "", "", err
	}
	var challengeID string
	err = s.repo.withTx(ctx, func(tx rowQuery) error {
		if err := s.repo.consumeRecovery(ctx, tx, userID, recoveryHash(s.pepper, strings.TrimSpace(recovery)), s.now()); err != nil {
			return err
		}
		if err := s.repo.replaceTOTP(ctx, tx, userID, nonce, ciphertext, s.now()); err != nil {
			return err
		}
		challengeID, err = s.repo.insertAdminChallenge(ctx, tx, userID, "reenroll", s.now().Add(adminChallengeTTL), s.now())
		if err != nil {
			return err
		}
		return insertAudit(ctx, tx, userID, "", "auth.admin_recovery", "user", userID, "recovery", map[string]any{"displayName": display})
	})
	if err != nil {
		return "", "", err
	}
	_ = ip
	return challengeID, key.URL(), nil
}

// ConfirmRecovery verifies the new authenticator and opens an admin session.
func (s *Service) ConfirmRecovery(ctx context.Context, challengeID, code, requestID, previousCookie string) (SessionResult, error) {
	return s.finishAdmin(ctx, challengeID, code, requestID, previousCookie, true)
}

// CheckCSRF rejects a mutating request whose token does not match the session.
func (s *Service) CheckCSRF(ctx context.Context, rawCookie, token string) error {
	row, err := s.current(ctx, rawCookie)
	if err != nil {
		return err
	}
	if token == "" || !hmacEqual(csrfHash(token), row.CSRFHash) {
		return &Failure{Code: "csrf", Message: "Request was rejected."}
	}
	return nil
}

// Principal is the server-resolved caller.
type Principal struct {
	UserID   string
	Email    string
	Admin    bool
	Audience string
}

// Principal loads the signed-in user from the session cookie.
func (s *Service) Principal(ctx context.Context, rawCookie string) (Principal, error) {
	row, err := s.current(ctx, rawCookie)
	if err != nil {
		return Principal{}, err
	}
	return Principal{UserID: row.UserID, Email: row.Email, Admin: row.PlatformRole == "platform_admin", Audience: row.Audience}, nil
}

// SecretStored reports whether plaintext authentication material was written to auth tables.
func (s *Service) SecretStored(ctx context.Context, code string) (bool, error) {
	return s.repo.plaintextInAuthTables(ctx, code)
}

func (s *Service) finishAdmin(ctx context.Context, challengeID, code, requestID, previousCookie string, recovery bool) (SessionResult, error) {
	var result SessionResult
	err := s.repo.withTx(ctx, func(tx rowQuery) error {
		userID, purpose, err := s.repo.consumeAdminChallenge(ctx, tx, challengeID, s.now())
		if err != nil {
			return &Failure{Code: "admin_rejected", Message: "Those credentials were not accepted."}
		}
		if recovery && purpose != "reenroll" || !recovery && purpose != "totp" {
			return &Failure{Code: "admin_rejected", Message: "Those credentials were not accepted."}
		}
		nonce, ciphertext, _, err := s.repo.adminSecret(ctx, tx, userID)
		if err != nil {
			return err
		}
		secret, err := open(s.totpKey, nonce, ciphertext)
		if err != nil {
			return err
		}
		step, ok := matchStep(code, string(secret), s.now())
		if !ok {
			return &Failure{Code: "totp_invalid", Message: "That authenticator code was not accepted."}
		}
		if err := s.repo.claimTOTPStep(ctx, tx, userID, step); err != nil {
			if errors.Is(err, errReplay) {
				return &Failure{Code: "totp_replay", Message: "That authenticator code was already used."}
			}
			return err
		}
		var email, display string
		if err := tx.QueryRow(ctx, `SELECT email, display_name FROM users WHERE id = $1::uuid`, userID).Scan(&email, &display); err != nil {
			return err
		}
		result, err = s.issue(ctx, tx, userID, email, display, "admin", false, false, "", previousCookie)
		if err != nil {
			return err
		}
		return insertAudit(ctx, tx, userID, "", "auth.admin_login", "session", result.Audience, requestID, map[string]any{"usedRecovery": recovery})
	})
	return result, err
}

func (s *Service) dispatch(ctx context.Context, purpose, email, ip string, payload []byte, deliver bool) (Pending, error) {
	now := s.now()
	var resendAt time.Time
	var code string
	err := s.repo.withTx(ctx, func(tx rowQuery) error {
		emailCount, ipCount, err := s.repo.countSends(ctx, tx, email, purpose, ip, now.Add(-sendWindow))
		if err != nil {
			return err
		}
		if emailCount >= emailSendLimit || ipCount >= ipSendLimit {
			_ = s.repo.recordAttempt(ctx, tx, email, ip, purpose, "throttled", now)
			return &Failure{Code: "rate_limited", Message: "Too many requests. Try again later."}
		}
		last, ok, err := s.repo.latestSend(ctx, tx, email, purpose)
		if err != nil {
			return err
		}
		if ok && now.Before(last.Add(resendWait)) {
			_ = s.repo.recordAttempt(ctx, tx, email, ip, purpose, "resend_wait", now)
			resendAt = last.Add(resendWait)
			return &Failure{Code: "resend_wait", Message: "Wait before requesting another code.", RetryAt: resendAt}
		}
		if !deliver {
			if err := s.repo.recordAttempt(ctx, tx, email, ip, purpose, "suppressed", now); err != nil {
				return err
			}
			resendAt = now.Add(resendWait)
			return nil
		}
		code, err = randomDigits()
		if err != nil {
			return err
		}
		if err := s.repo.supersedeOpen(ctx, tx, email, purpose, now); err != nil {
			return err
		}
		expires := now.Add(otpTTL)
		if err := s.repo.insertChallenge(ctx, tx, email, purpose, CodeHash(s.pepper, purpose, email, code), ip, expires, payload); err != nil {
			return err
		}
		if err := s.repo.recordAttempt(ctx, tx, email, ip, purpose, "sent", now); err != nil {
			return err
		}
		resendAt = now.Add(resendWait)
		return nil
	})
	if err != nil {
		return Pending{}, err
	}
	if !deliver {
		return Pending{Message: pendingMessage, ResendAvailableAt: resendAt}, nil
	}
	sendErr := s.sender.Send(ctx, mail.Message{
		To:      email,
		Subject: "Your Varyaa sign-in code",
		Text:    "Your Varyaa verification code is " + code + ".\nIt expires in 10 minutes. If you did not request it, ignore this email.\n",
	})
	if sendErr != nil {
		_ = s.repo.withTx(ctx, func(tx rowQuery) error {
			return s.repo.supersedeOpen(ctx, tx, email, purpose, s.now())
		})
		return Pending{}, errors.New("email delivery failed")
	}
	return Pending{Message: pendingMessage, ResendAvailableAt: resendAt}, nil
}

func (s *Service) consume(ctx context.Context, tx rowQuery, purpose, email, code string) ([]byte, error) {
	row, err := s.repo.lockLatest(ctx, tx, email, purpose)
	if err != nil {
		if errors.Is(err, platform.ErrNotFound) {
			return nil, &Failure{Code: "otp_invalid", Message: "That code is not valid."}
		}
		return nil, err
	}
	now := s.now()
	if !row.ExpiresAt.After(now) {
		return nil, &Failure{Code: "otp_expired", Message: "That code has expired. Request a new one."}
	}
	if row.AttemptCount >= maxAttempts {
		return nil, &Failure{Code: "otp_locked", Message: "Too many incorrect attempts. Request a new code."}
	}
	if !hmacEqual(row.CodeHash, CodeHash(s.pepper, purpose, email, strings.TrimSpace(code))) {
		count, err := s.repo.incrementAttempts(ctx, tx, row.ID)
		if err != nil {
			return nil, err
		}
		if count >= maxAttempts {
			return nil, commitError{err: &Failure{Code: "otp_locked", Message: "Too many incorrect attempts. Request a new code."}}
		}
		return nil, commitError{err: &Failure{Code: "otp_invalid", Message: "That code is not valid."}}
	}
	if err := s.repo.markConsumed(ctx, tx, row.ID, now); err != nil {
		return nil, &Failure{Code: "otp_invalid", Message: "That code is not valid."}
	}
	return row.Payload, nil
}

func (s *Service) issue(ctx context.Context, tx rowQuery, userID, email, display, audience string, keep, selection bool, campaignRef, previousCookie string) (SessionResult, error) {
	if previousCookie != "" {
		if err := s.repo.revokeHash(ctx, tx, sessionHash(s.sessionSecret, previousCookie), s.now()); err != nil {
			return SessionResult{}, err
		}
	}
	raw, err := randomToken()
	if err != nil {
		return SessionResult{}, err
	}
	csrf, err := randomToken()
	if err != nil {
		return SessionResult{}, err
	}
	sealed, err := sealCSRF(s.sessionSecret, csrf)
	if err != nil {
		return SessionResult{}, err
	}
	now := s.now()
	expires := now.Add(companyIdle)
	switch audience {
	case "company":
		if !keep {
			expires = now.Add(companyShortSession)
		}
	case "admin":
		expires = now.Add(adminSession)
		keep = false
	case "recipient":
		expires = now.Add(trackingSession)
		keep = false
	default:
		return SessionResult{}, platform.ErrInvalid
	}
	_, err = s.repo.insertSession(ctx, tx, newSession{
		UserID:        userID,
		TokenHash:     sessionHash(s.sessionSecret, raw),
		CSRFHash:      csrfHash(csrf),
		CSRFSealed:    sealed,
		Audience:      audience,
		ExpiresAt:     expires,
		KeepSignedIn:  keep,
		SelectionOpen: selection,
		CampaignRef:   campaignRef,
		CreatedAt:     now,
	})
	if err != nil {
		return SessionResult{}, err
	}
	var companies []membershipRow
	if audience != "recipient" {
		companies, err = s.repo.listMemberships(ctx, tx, userID)
		if err != nil {
			return SessionResult{}, err
		}
	}
	return SessionResult{
		RawToken:      raw,
		CSRFToken:     csrf,
		ExpiresAt:     expires,
		Audience:      audience,
		KeepSignedIn:  keep,
		SelectionOpen: selection,
		CampaignRef:   campaignRef,
		User:          UserView{Email: email, DisplayName: display},
		Companies:     toViews(companies),
	}, nil
}

func (s *Service) current(ctx context.Context, raw string) (sessionRow, error) {
	if raw == "" {
		return sessionRow{}, platform.ErrUnauthenticated
	}
	row, err := s.repo.findSession(ctx, s.repo.pool, sessionHash(s.sessionSecret, raw))
	if err != nil {
		if errors.Is(err, platform.ErrNotFound) {
			return sessionRow{}, platform.ErrUnauthenticated
		}
		return sessionRow{}, err
	}
	now := s.now()
	if row.RevokedAt != nil || !row.ExpiresAt.After(now) {
		_ = s.repo.revokeID(ctx, s.repo.pool, row.ID, now)
		return sessionRow{}, platform.ErrUnauthenticated
	}
	if row.Audience == "company" && row.KeepSignedIn {
		expires := now.Add(companyIdle)
		if err := s.repo.touchCompanySession(ctx, s.repo.pool, row.ID, now, expires); err != nil {
			return sessionRow{}, err
		}
		row.ExpiresAt = expires
		row.LastActivity = now
	}
	return row, nil
}

func (s *Service) companies(ctx context.Context, email string) ([]CompanyView, error) {
	userID, _, _, _, exists, err := s.repo.userByEmail(ctx, s.repo.pool, normalizeEmail(email))
	if err != nil || !exists {
		return []CompanyView{}, err
	}
	rows, err := s.repo.listMemberships(ctx, s.repo.pool, userID)
	if err != nil {
		return nil, err
	}
	return toViews(rows), nil
}

func sessionFromRow(row sessionRow, raw, csrf string, companies []membershipRow) SessionResult {
	return SessionResult{
		RawToken:      raw,
		CSRFToken:     csrf,
		ExpiresAt:     row.ExpiresAt,
		Audience:      row.Audience,
		KeepSignedIn:  row.KeepSignedIn,
		SelectionOpen: row.SelectionOpen,
		CampaignRef:   row.CampaignRef,
		User:          UserView{Email: row.Email, DisplayName: row.DisplayName},
		Companies:     toViews(companies),
	}
}

func toViews(rows []membershipRow) []CompanyView {
	out := make([]CompanyView, 0, len(rows))
	for _, row := range rows {
		out = append(out, CompanyView{ID: row.CompanyID, LegalName: row.LegalName, DisplayName: row.DisplayName, Role: row.Role})
	}
	return out
}

func validateRegistration(in Registration) error {
	fields := map[string]string{}
	if strings.TrimSpace(in.LegalName) == "" {
		fields["legalName"] = "Enter your company legal name."
	}
	if strings.TrimSpace(in.HRName) == "" {
		fields["hrName"] = "Enter the HR contact name."
	}
	if !validEmail(in.WorkEmail) {
		fields["workEmail"] = "Enter a valid work email."
	}
	if !validPhone(in.Phone) {
		fields["phone"] = "Enter a phone number."
	}
	if !in.Consent {
		fields["consent"] = "Accept the Terms, Privacy and Data Processing notices."
	}
	if website := strings.TrimSpace(in.Website); website != "" && !validWebsite(website) {
		fields["website"] = "Enter a valid website."
	}
	switch strings.TrimSpace(in.CompanySize) {
	case "", "under-10", "10-249", "250-999":
	default:
		fields["companySize"] = "Choose a company size."
	}
	if len(fields) > 0 {
		return &platform.ValidationError{Fields: fields}
	}
	return nil
}

func validEmail(email string) bool {
	email = normalizeEmail(email)
	at := strings.Index(email, "@")
	return at > 0 && at < len(email)-1 && !strings.ContainsAny(email, " \t")
}

func validPhone(phone string) bool {
	digits := 0
	for _, r := range strings.TrimSpace(phone) {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '+' || r == ' ' || r == '-':
		default:
			return false
		}
	}
	return digits >= 8 && digits <= 15
}

func validWebsite(value string) bool {
	return strings.HasPrefix(value, "https://") || strings.HasPrefix(value, "http://")
}

func hasLetterAndDigit(value string) bool {
	letter, digit := false, false
	for _, r := range value {
		switch {
		case r >= '0' && r <= '9':
			digit = true
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			letter = true
		}
	}
	return letter && digit
}

func hmacEqual(left, right string) bool {
	return len(left) == len(right) && subtleEqual(left, right)
}

func subtleEqual(left, right string) bool {
	var diff byte
	for i := 0; i < len(left); i++ {
		diff |= left[i] ^ right[i]
	}
	return diff == 0
}

func matchStep(code, secret string, now time.Time) (int64, bool) {
	const period int64 = 30
	base := now.UTC().Unix() / period
	opts := totp.ValidateOpts{Period: 30, Skew: 0, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1}
	for _, step := range []int64{base, base - 1} {
		if step < 0 {
			continue
		}
		ok, err := totp.ValidateCustom(code, secret, time.Unix(step*period, 0).UTC(), opts)
		if err == nil && ok {
			return step, true
		}
	}
	return 0, false
}
