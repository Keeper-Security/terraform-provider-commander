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
// ends. `pam connection jit --elevation-expiry` accepts a duration between 5
// minutes and 365 days and prints it back as "1 day 12 hours 30 minutes". The
// provider accepts a single value in one unit only (10m, 10h or 10d), not a
// combination of units. The functions below parse that form so a bad value
// fails at plan time, and so the printed value can be compared with the
// configured one.

const (
	minutesPerHour = 60
	minutesPerDay  = 24 * minutesPerHour

	// ElevationExpiryMinMinutes and ElevationExpiryMaxMinutes are Commander's bounds (5 minutes, 365 days).
	ElevationExpiryMinMinutes = 5
	ElevationExpiryMaxMinutes = 365 * minutesPerDay
)

var (
	expiryDurationPattern = regexp.MustCompile(`^([0-9]+)([dhm])$`)
	expiryPrintedPart     = regexp.MustCompile(`(\d+)\s*(day|hour|minute|second)s?`)
)

// ParseElevationExpiry converts an elevation expiry such as "30m", "2h" or
// "10d" to minutes.
func ParseElevationExpiry(value string) (int, error) {
	text := strings.ToLower(strings.TrimSpace(value))
	match := expiryDurationPattern.FindStringSubmatch(text)
	if match == nil {
		return 0, fmt.Errorf("invalid elevation expiry %q: invalid format, only a single value such as 10d, 10h or 10m can be used, "+
			"not a combination of days, hours and minutes", value)
	}
	amount, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, fmt.Errorf("elevation expiry %q is out of range: it must be between 5m and 365d", value)
	}
	perUnit := map[string]int{"d": minutesPerDay, "h": minutesPerHour, "m": 1}[match[2]]
	if amount > ElevationExpiryMaxMinutes {
		return 0, fmt.Errorf("elevation expiry %q is out of range: it must be between 5m and 365d", value)
	}
	total := amount * perUnit
	if total < ElevationExpiryMinMinutes || total > ElevationExpiryMaxMinutes {
		return 0, fmt.Errorf("elevation expiry %q is out of range: it must be between 5m and 365d", value)
	}
	return total, nil
}

// formatElevationExpiry writes minutes in the largest single unit that holds
// them exactly: 1440 as "1d", 90 as "90m".
func formatElevationExpiry(minutes int) string {
	switch {
	case minutes%minutesPerDay == 0:
		return fmt.Sprintf("%dd", minutes/minutesPerDay)
	case minutes%minutesPerHour == 0:
		return fmt.Sprintf("%dh", minutes/minutesPerHour)
	}
	return fmt.Sprintf("%dm", minutes)
}

// parsePrintedElevationExpiry reads the expiry `pam connection jit --show`
// prints, such as "1 day 12 hours 30 minutes", as a single value ("2190m"). It returns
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
	return "Must be a single value such as 10m, 10h or 10d, from 5m to 365d."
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
