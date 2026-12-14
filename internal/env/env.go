// Package env loads the Allmend configuration from ALLMEND_* environment
// variables. Unknown ALLMEND_* variables are an error, so typos fail fast.
package env

import (
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Config is the complete runtime configuration.
type Config struct {
	Addr         string // listen address, default ":8080"
	DataDir      string // holds allmend.db and backup/, default "data"
	BaseURL      *url.URL
	AdminEmail   string // first admin; created at startup if missing
	AdminPWHash  string // optional break-glass argon2id hash for the first admin
	SecureCookie bool   // default true; false only for plain-HTTP development

	GoogleClientID     string
	GoogleClientSecret string

	BaseCurrency string // ISO 4217, default EUR

	AlphaVantageKey string
	EODHDKey        string // SIX prices (ADR six-prices-eodhd)
	FrankfurterURL  string

	// AppName is shown in the page title, the header and as the name of the
	// installed app (web app manifest), default "Allmend".
	AppName string
}

// DBPath is the path of the Allmend database file.
func (c Config) DBPath() string { return filepath.Join(c.DataDir, "allmend.db") }

// BackupDir is where pre-migration backups are written.
func (c Config) BackupDir() string { return filepath.Join(c.DataDir, "backup") }

// GoogleEnabled reports whether Google login is configured.
func (c Config) GoogleEnabled() bool { return c.GoogleClientID != "" }

var known = map[string]bool{
	"ALLMEND_ADDR": true, "ALLMEND_DATA_DIR": true, "ALLMEND_BASE_URL": true,
	"ALLMEND_ADMIN_EMAIL": true, "ALLMEND_ADMIN_PASSWORD_HASH": true,
	"ALLMEND_SECURE_COOKIE": true, "ALLMEND_GOOGLE_CLIENT_ID": true,
	"ALLMEND_GOOGLE_CLIENT_SECRET": true, "ALLMEND_ALPHAVANTAGE_KEY": true, "ALLMEND_EODHD_KEY": true,
	"ALLMEND_BASE_CURRENCY": true, "ALLMEND_FRANKFURTER_URL": true,
	"ALLMEND_APP_NAME": true,
}

// maxAppName keeps the name readable in the header and under the app icon.
const maxAppName = 30

// Load reads the configuration from environ (os.Environ() format).
func Load(environ []string) (Config, error) {
	vars, errs := allmendVars(environ)
	c := Config{
		Addr:               or(vars["ALLMEND_ADDR"], ":8080"),
		DataDir:            or(vars["ALLMEND_DATA_DIR"], "data"),
		AdminEmail:         strings.ToLower(strings.TrimSpace(vars["ALLMEND_ADMIN_EMAIL"])),
		AdminPWHash:        vars["ALLMEND_ADMIN_PASSWORD_HASH"],
		GoogleClientID:     vars["ALLMEND_GOOGLE_CLIENT_ID"],
		GoogleClientSecret: vars["ALLMEND_GOOGLE_CLIENT_SECRET"],
		AlphaVantageKey:    vars["ALLMEND_ALPHAVANTAGE_KEY"],
		EODHDKey:           vars["ALLMEND_EODHD_KEY"],
		FrankfurterURL:     vars["ALLMEND_FRANKFURTER_URL"],
		SecureCookie:       true,
		BaseCurrency:       or(vars["ALLMEND_BASE_CURRENCY"], "EUR"),
		AppName:            or(vars["ALLMEND_APP_NAME"], "Allmend"),
	}
	if err := validAppName(c.AppName); err != nil {
		errs = append(errs, fmt.Errorf("ALLMEND_APP_NAME: %w", err))
	}
	if len(c.BaseCurrency) != 3 || strings.ToUpper(c.BaseCurrency) != c.BaseCurrency {
		errs = append(errs, errors.New("ALLMEND_BASE_CURRENCY must be an upper-case ISO 4217 code"))
	}
	if v, ok := vars["ALLMEND_SECURE_COOKIE"]; ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("ALLMEND_SECURE_COOKIE: %w", err))
		}
		c.SecureCookie = b
	}
	if err := validAdminEmail(c.AdminEmail); err != nil {
		errs = append(errs, err)
	}
	var err error
	if c.BaseURL, err = baseURL(or(vars["ALLMEND_BASE_URL"], "http://localhost:8080")); err != nil {
		errs = append(errs, err)
	}
	errs = append(errs, c.loginErrors()...)
	if len(errs) > 0 {
		return Config{}, fmt.Errorf("env.Load: %w", errors.Join(errs...))
	}
	return c, nil
}

// allmendVars collects the ALLMEND_ variables of environ; unknown ones are errors.
func allmendVars(environ []string) (map[string]string, []error) {
	vars := map[string]string{}
	var errs []error
	for _, kv := range environ {
		k, v, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(k, "ALLMEND_") {
			continue
		}
		if !known[k] {
			errs = append(errs, fmt.Errorf("unknown variable %s", k))
			continue
		}
		vars[k] = v
	}
	return vars, errs
}

func validAdminEmail(e string) error {
	if e == "" {
		return errors.New("ALLMEND_ADMIN_EMAIL is required")
	}
	if a, err := mail.ParseAddress(e); err != nil || a.Address != e {
		return errors.New("ALLMEND_ADMIN_EMAIL is not a plain e-mail address")
	}
	return nil
}

// baseURL reads ALLMEND_BASE_URL: scheme://host[:port] without path.
func baseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return nil, fmt.Errorf("ALLMEND_BASE_URL: %w", err)
	case u.Scheme != "https" && u.Scheme != "http", u.Host == "", u.Path != "" && u.Path != "/", u.RawQuery != "":
		return nil, errors.New("ALLMEND_BASE_URL must be scheme://host[:port] without path")
	}
	u.Path = ""
	return u, nil
}

// loginErrors checks that at least one login works and Google gets https.
func (c Config) loginErrors() []error {
	var errs []error
	if (c.GoogleClientID == "") != (c.GoogleClientSecret == "") {
		errs = append(errs, errors.New("set both ALLMEND_GOOGLE_CLIENT_ID and ALLMEND_GOOGLE_CLIENT_SECRET, or neither"))
	}
	if c.GoogleEnabled() && c.BaseURL != nil && c.BaseURL.Scheme != "https" && c.BaseURL.Hostname() != "localhost" {
		errs = append(errs, errors.New("login with Google needs an https ALLMEND_BASE_URL"))
	}
	if !c.GoogleEnabled() && c.AdminPWHash == "" {
		errs = append(errs, errors.New("without Google login ALLMEND_ADMIN_PASSWORD_HASH is required"))
	}
	return errs
}

// validAppName rejects names that would not show as typed: surrounding or
// repeated blanks, control characters, more than maxAppName characters.
func validAppName(n string) error {
	switch {
	case strings.TrimSpace(n) != n || strings.Contains(n, "  "):
		return errors.New("no leading, trailing or double blanks")
	case utf8.RuneCountInString(n) > maxAppName:
		return fmt.Errorf("at most %d characters", maxAppName)
	case !utf8.ValidString(n) || strings.ContainsFunc(n, unicode.IsControl):
		return errors.New("no control characters")
	}
	return nil
}

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
