package auth

import (
	"net/mail"
	"strings"
	"unicode/utf8"
)

const (
	minPasswordLength = 15
	maxPasswordLength = 256
)

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type registration struct {
	credentials
	FirstName      string      `json:"first_name"`
	LastName       string      `json:"last_name"`
	AccountType    AccountType `json:"account_type"`
	Phone          *string     `json:"phone"`
	Nickname       *string     `json:"nickname"`
	StorefrontName *string     `json:"storefront_name"`
}

func (c *credentials) validate(minimum int) bool {
	c.Email = strings.ToLower(strings.TrimSpace(c.Email))
	if len(c.Email) < 3 || len(c.Email) > 320 || !textLength(c.Password, minimum, maxPasswordLength) {
		return false
	}
	for i := range len(c.Email) {
		if c.Email[i] < '!' || c.Email[i] > '~' {
			return false
		}
	}
	address, err := mail.ParseAddress(c.Email)
	return err == nil && address.Name == "" && address.Address == c.Email
}

func (r *registration) validate() bool {
	r.FirstName = strings.TrimSpace(r.FirstName)
	r.LastName = strings.TrimSpace(r.LastName)
	r.Phone = optionalText(r.Phone)
	r.Nickname = optionalText(r.Nickname)
	r.StorefrontName = optionalText(r.StorefrontName)
	if !r.credentials.validate(minPasswordLength) || !databaseText(r.FirstName, 1, 100) ||
		!databaseText(r.LastName, 1, 100) || (r.Phone != nil && !databaseText(*r.Phone, 1, 40)) {
		return false
	}
	switch r.AccountType {
	case Buyer:
		return r.StorefrontName == nil && (r.Nickname == nil || databaseText(*r.Nickname, 2, 40))
	case Seller:
		return r.Nickname == nil && r.StorefrontName != nil && databaseText(*r.StorefrontName, 2, 120)
	default:
		return false
	}
}

func optionalText(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func textLength(value string, minimum, maximum int) bool {
	length := utf8.RuneCountInString(value)
	return length >= minimum && length <= maximum
}

func databaseText(value string, minimum, maximum int) bool {
	return !strings.ContainsRune(value, 0) && textLength(value, minimum, maximum)
}
