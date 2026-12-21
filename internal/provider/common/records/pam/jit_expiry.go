// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamrecords

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The JIT elevation expiry is the time after which the elevated privilege
// ends. `pam connection jit --elevation-expiry` accepts a duration
// (<n>d<n>h<n>m, units in that order, or a whole number of minutes) between
// 5 minutes and 365 days, and prints it back as "1 day 12 hours 30 minutes".
// The functions below mirror that parsing so a bad value fails at plan time and
// so the printed value can be compared with the configured one.

const (
	minutesPerHour = 60
	minutesPerDay  = 24 * minutesPerHour

	// ElevationExpiryMinMinutes and ElevationExpiryMaxMinutes are Commander's bounds (5 minutes, 365 days).
	ElevationExpiryMinMinutes = 5
	ElevationExpiryMaxMinutes = 365 * minutesPerDay
)

var (
	expiryDurationPattern = regexp.MustCompile(`^(?:([0-9]+)d)?(?:([0-9]+)h)?(?:([0-9]+)m)?$`)
	expiryWholeNumber     = regexp.MustCompile(`^[0-9]+$`)
	expiryPrintedPart     = regexp.MustCompile(`(\d+)\s*(day|hour|minute|second)s?`)
)

// ParseElevationExpiry converts an elevation expiry such as "30m", "2h",
// "1d12h30m" or "90" (minutes) to minutes, with the rules of Commander.
func ParseElevationExpiry(value string) (int, error) {
	text := strings.ToLower(strings.TrimSpace(value))
	invalid := fmt.Errorf("invalid elevation expiry %q: invalid format, only a single value such as 10d, 10h or 10m can be used, "+
		"not a combination of days, hours and minutes", value)

	total := 0
	if expiryWholeNumber.MatchString(text) {
		minutes, err := strconv.Atoi(text)
		if err != nil {
			return 0, invalid
		}
		total = minutes
	} else {
		match := expiryDurationPattern.FindStringSubmatch(text)
		if text == "" || match == nil {
			return 0, invalid
		}
		units := []struct {
			name    string
			limit   int
			minutes int
		}{{"d", 0, minutesPerDay}, {"h", 23, minutesPerHour}, {"m", 59, 1}}
		leading := true
		for i, u := range units {
			if match[i+1] == "" {
				continue
			}
			amount, err := strconv.Atoi(match[i+1])
			if err != nil {
				return 0, invalid
			}
			if !leading && amount > u.limit {
				return 0, fmt.Errorf("invalid elevation expiry %q: %d%s is too large after a larger unit (maximum %d%s)",
					value, amount, u.name, u.limit, u.name)
			}
			leading = false
			total += amount * u.minutes
		}
	}
	if total < ElevationExpiryMinMinutes || total > ElevationExpiryMaxMinutes {
		return 0, fmt.Errorf("elevation expiry %q is out of range: it must be between 5m and 365d", value)
	}
	return total, nil
}

// formatElevationExpiry writes minutes as <n>d<n>h<n>m, leaving out zero units.
func formatElevationExpiry(minutes int) string {
	var b strings.Builder
	if d := minutes / minutesPerDay; d > 0 {
		fmt.Fprintf(&b, "%dd", d)
	}
	if h := minutes % minutesPerDay / minutesPerHour; h > 0 {
		fmt.Fprintf(&b, "%dh", h)
	}
	if m := minutes % minutesPerHour; m > 0 {
		fmt.Fprintf(&b, "%dm", m)
	}
	return b.String()
}

// parsePrintedElevationExpiry reads the expiry `pam connection jit --show`
// prints, such as "1 day 12 hours 30 minutes", as <n>d<n>h<n>m. It returns
// null for "not set" or anything it cannot read as a duration. Seconds, which
// the command does not accept, are dropped.
func parsePrintedElevationExpiry(printed string) types.String {
	parts := expiryPrintedPart.FindAllStringSubmatch(printed, -1)
	if len(parts) == 0 {
		return types.StringNull()
	}
	minutes := 0
	for _, p := range parts {
		amount, err := strconv.Atoi(p[1])
		if err != nil {
			return types.StringNull()
		}
		switch p[2] {
		case "day":
			minutes += amount * minutesPerDay
		case "hour":
			minutes += amount * minutesPerHour
		case "minute":
			minutes += amount
		}
	}
	if minutes == 0 {
		return types.StringNull()
	}
	return types.StringValue(formatElevationExpiry(minutes))
}

// keepEquivalentExpiry keeps the configured spelling of the elevation expiry
// ("90m") when the stored one ("1h30m") is the same duration, so a different
// spelling does not show as drift.
func keepEquivalentExpiry(remote, existing types.String) types.String {
	if !isSet(remote) || !isSet(existing) {
		return remote
	}
	want, err := ParseElevationExpiry(existing.ValueString())
	if err != nil {
		return remote
	}
	got, err := ParseElevationExpiry(remote.ValueString())
	if err != nil || got != want {
		return remote
	}
	return existing
}

// elevationExpiryValidator checks the format and range of elevation_expiry.
type elevationExpiryValidator struct{}

// ElevationExpiryValidator validates the elevation_expiry attribute.
func ElevationExpiryValidator() validator.String { return elevationExpiryValidator{} }

func (elevationExpiryValidator) Description(_ context.Context) string {
	return "Must be <n>d<n>h<n>m or a whole number of minutes, from 5m to 365d."
}

func (v elevationExpiryValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (elevationExpiryValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if !isSet(req.ConfigValue) {
		return
	}
	if _, err := ParseElevationExpiry(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid Elevation Expiry", err.Error())
	}
}

// jitElevationExpiryValidator mirrors the `pam connection jit` rule: the
// elevation expiry needs elevate to be true.
type jitElevationExpiryValidator struct{}

// JitElevationExpiryValidator requires elevate = true when elevation_expiry is set.
func JitElevationExpiryValidator() validator.Object { return jitElevationExpiryValidator{} }

func (jitElevationExpiryValidator) Description(_ context.Context) string {
	return "elevation_expiry requires elevate to be true."
}

func (v jitElevationExpiryValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (jitElevationExpiryValidator) ValidateObject(_ context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	attrs := req.ConfigValue.Attributes()
	expiry, ok := attrs["elevation_expiry"].(types.String)
	if !ok || !isSet(expiry) {
		return
	}
	elevate, ok := attrs["elevate"].(types.Bool)
	if !ok || elevate.IsUnknown() {
		return
	}
	if elevate.IsNull() || !elevate.ValueBool() {
		resp.Diagnostics.AddAttributeError(
			req.Path.AtName("elevation_expiry"),
			"Invalid JIT Attribute",
			"elevation_expiry requires elevate to be true.",
		)
	}
}

// JitValidators returns the validators of a jit block.
func JitValidators() []validator.Object {
	return []validator.Object{JitDomainDirectoryValidator(), JitBaseDistinguishedNameValidator(), JitElevationExpiryValidator()}
}
