package utils

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExactEmailDomain(t *testing.T) {
	policy, err := NewEmailPolicy(" MRIU.EDU.IN , second.example.test ", "production", "")
	require.NoError(t, err)
	for _, address := range []string{"x@mriu.edu.in", "O'Connor+trip@MRIU.EDU.IN", "x@second.example.test"} {
		require.NoError(t, policy.Check(address), "%s", address)
	}
	for _, address := range []string{"x@mriu.edu.in.evil.com", "x@sub.mriu.edu.in", "x@notmriu.edu.in"} {
		require.ErrorIs(t, policy.Check(address), ErrEmailDomainNotAllowed, "%s", address)
	}
	for _, address := range []string{"Name <x@mriu.edu.in>", "x@mriu.edu.in (comment)", "x@@mriu.edu.in", "x@mriu.edu.in."} {
		require.ErrorIs(t, policy.Check(address), ErrInvalidEmail, "%s", address)
	}
}

func TestTestEmailAllowlistOnlyAppliesToExactAddressInStaging(t *testing.T) {
	for _, env := range []string{"production", "", "development"} {
		policy, err := NewEmailPolicy("mriu.edu.in", env, "Test.One@outside.example")
		require.NoError(t, err)
		require.ErrorIs(t, policy.Check("test.one@outside.example"), ErrEmailDomainNotAllowed)
	}
	staging, err := NewEmailPolicy("mriu.edu.in", "staging", " Test.One@outside.example ")
	require.NoError(t, err)
	require.NoError(t, staging.Check("test.one@outside.example"))
	require.ErrorIs(t, staging.Check("test.two@outside.example"), ErrEmailDomainNotAllowed)
	require.ErrorIs(t, staging.Check("test.one+alias@outside.example"), ErrEmailDomainNotAllowed)
	_, err = NewEmailPolicy("mriu.edu.in", "production", "not an email")
	require.NoError(t, err)
	_, err = NewEmailPolicy("mriu.edu.in", "staging", "not an email")
	require.Error(t, err)
}

func TestEmailPolicyRequiresExactConfiguredDomains(t *testing.T) {
	for _, domains := range []string{"", "*.mriu.edu.in", "@mriu.edu.in", "mriu.edu.in.", "mriu.edu.in,"} {
		_, err := NewEmailPolicy(domains, "production", "")
		require.Error(t, err, "%s", domains)
	}
}
