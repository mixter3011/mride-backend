package utils

import (
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalidEmail          = errors.New("invalid email format")
	ErrEmailDomainNotAllowed = errors.New("email domain is not allowed")
	domainLabel              = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

type EmailPolicy struct {
	domains       map[string]struct{}
	testAddresses map[string]struct{}
}

func NewEmailPolicy(domains, environment, testAllowlist string) (EmailPolicy, error) {
	policy := EmailPolicy{domains: make(map[string]struct{})}
	for _, entry := range strings.Split(domains, ",") {
		domain := strings.ToLower(strings.TrimSpace(entry))
		if !validEmailDomain(domain) {
			return EmailPolicy{}, errors.New("ALLOWED_EMAIL_DOMAINS must contain comma-separated exact email domains")
		}
		policy.domains[domain] = struct{}{}
	}

	if strings.EqualFold(strings.TrimSpace(environment), "staging") && strings.TrimSpace(testAllowlist) != "" {
		policy.testAddresses = make(map[string]struct{})
		for _, entry := range strings.Split(testAllowlist, ",") {
			address := strings.TrimSpace(entry)
			if !ValidEmail(address) {
				return EmailPolicy{}, errors.New("TEST_EMAIL_ALLOWLIST must contain comma-separated email addresses")
			}
			policy.testAddresses[strings.ToLower(address)] = struct{}{}
		}
	}
	return policy, nil
}

func (p EmailPolicy) Check(email string) error {
	if !ValidEmail(email) {
		return ErrInvalidEmail
	}
	domain := strings.ToLower(email[strings.LastIndexByte(email, '@')+1:])
	if _, ok := p.domains[domain]; ok {
		return nil
	}
	if _, ok := p.testAddresses[strings.ToLower(email)]; ok {
		return nil
	}
	return ErrEmailDomainNotAllowed
}

func ValidEmail(email string) bool {
	address, err := mail.ParseAddress(email)
	return err == nil && address.Address == email && address.Name == "" &&
		validEmailDomain(strings.ToLower(email[strings.LastIndexByte(email, '@')+1:]))
}

func validEmailDomain(domain string) bool {
	if len(domain) > 253 || !strings.Contains(domain, ".") {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if !domainLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func ValidPhone(phone string) bool {
	re := regexp.MustCompile(`^\+?[1-9]\d{1,14}$`)
	return re.MatchString(phone)
}

func ValidPwd(pwd string) bool {
	return len(pwd) <= 72 && utf8.RuneCountInString(pwd) >= 8 &&
		strings.ContainsFunc(pwd, unicode.IsUpper) && strings.ContainsFunc(pwd, unicode.IsDigit)
}
