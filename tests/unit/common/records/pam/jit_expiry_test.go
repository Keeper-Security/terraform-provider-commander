// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamrecords_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	commonpamrecords "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/pam"
)

func TestParseElevationExpiry(t *testing.T) {
	valid := map[string]int{
		"5": 5, "30": 30, "30m": 30, "2h": 120, "1d": 1440, "1d12h30m": 2190, " 2H ": 120,
		"36h36m": 2196, "364d23h59m": 525599, "365d": 525600, "5m": 5,
	}
	for in, want := range valid {
		if got, err := commonpamrecords.ParseElevationExpiry(in); err != nil || got != want {
			t.Errorf("%q: got %d (err %v), want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "abc", "1h1d", "4m", "366d", "365d1m", "1d25h", "1h60m", "1.5h", "10s", "-5m", "1 d"} {
		if got, err := commonpamrecords.ParseElevationExpiry(in); err == nil {
			t.Errorf("%q: expected an error, got %d", in, got)
		}
	}
}

func TestJitElevationExpiryValidator(t *testing.T) {
	obj := func(elevate types.Bool, expiry types.String) types.Object {
		attrTypes := map[string]attr.Type{"elevate": types.BoolType, "elevation_expiry": types.StringType}
		return types.ObjectValueMust(attrTypes, map[string]attr.Value{"elevate": elevate, "elevation_expiry": expiry})
	}
	cases := []struct {
		name    string
		elevate types.Bool
		expiry  types.String
		wantErr bool
	}{
		{"expiry with elevate", types.BoolValue(true), types.StringValue("30m"), false},
		{"expiry without elevate", types.BoolNull(), types.StringValue("30m"), true},
		{"expiry with elevate false", types.BoolValue(false), types.StringValue("30m"), true},
		{"no expiry", types.BoolValue(false), types.StringNull(), false},
		{"elevate unknown", types.BoolUnknown(), types.StringValue("30m"), false},
	}
	for _, c := range cases {
		req := validator.ObjectRequest{Path: path.Root("jit"), ConfigValue: obj(c.elevate, c.expiry)}
		resp := &validator.ObjectResponse{}
		commonpamrecords.JitElevationExpiryValidator().ValidateObject(context.Background(), req, resp)
		if resp.Diagnostics.HasError() != c.wantErr {
			t.Errorf("%s: error = %v, want %v", c.name, resp.Diagnostics.HasError(), c.wantErr)
		}
	}

	for in, wantErr := range map[string]bool{"30m": false, "1d12h30m": false, "10": false, "2": true, "4m": true, "x": true} {
		resp := &validator.StringResponse{}
		commonpamrecords.ElevationExpiryValidator().ValidateString(context.Background(),
			validator.StringRequest{Path: path.Root("elevation_expiry"), ConfigValue: types.StringValue(in)}, resp)
		if resp.Diagnostics.HasError() != wantErr {
			t.Errorf("%q: error = %v, want %v", in, resp.Diagnostics.HasError(), wantErr)
		}
	}
}

func TestParseJitShowOutput_ElevationExpiry(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		want  types.String
	}{
		{"days hours minutes", []string{"Elevate: True", "Elevation Expiry: 1 day 12 hours 30 minutes"}, types.StringValue("1d12h30m")},
		{"plural days only", []string{"Elevate: True", "Elevation Expiry: 2 days"}, types.StringValue("2d")},
		{"minutes only", []string{"Elevate: True", "Elevation Expiry: 30 minutes"}, types.StringValue("30m")},
		{"hour singular", []string{"Elevate: True", "Elevation Expiry: 1 hour"}, types.StringValue("1h")},
		{"seconds are dropped", []string{"Elevate: True", "Elevation Expiry: 5 minutes 20 seconds"}, types.StringValue("5m")},
		{"not set", []string{"Elevate: True", "Elevation Expiry: not set"}, types.StringNull()},
		{"absent", []string{"Elevate: True"}, types.StringNull()},
	}
	for _, c := range cases {
		got := commonpamrecords.ParseJitShowOutput(joinLines(c.lines))
		if got == nil || !got.ElevationExpiry.Equal(c.want) {
			t.Errorf("%s: got %+v, want %v", c.name, got, c.want)
		}
	}
	// A stale expiry on a resource with no JIT settings is not JIT settings.
	if got := commonpamrecords.ParseJitShowOutput(joinLines([]string{"No JIT settings configured.", "Elevation Expiry: 30 minutes"})); got != nil {
		t.Errorf("expected nil, got %+v", got)
	}
}

func joinLines(lines []string) string {
	out := ""
	for _, l := range lines {
		out += l + "\n"
	}
	return out
}

func TestRefreshJitSettings_KeepsConfiguredExpirySpelling(t *testing.T) {
	existing := &commonpamrecords.CommonPamSettingsJitResourceModel{Elevate: types.BoolValue(true), ElevationExpiry: types.StringValue("90m")}
	cases := []struct {
		name, printed string
		want          types.String
	}{
		{"same duration keeps the configured spelling", "Elevation Expiry: 1 hour 30 minutes", types.StringValue("90m")},
		{"changed outside Terraform shows as drift", "Elevation Expiry: 2 hours", types.StringValue("2h")},
		{"removed outside Terraform shows as drift", "Elevation Expiry: not set", types.StringNull()},
	}
	for _, c := range cases {
		am, _, closeFn := newJitApiManager(t, func(string) interface{} { return []string{"Elevate: True", c.printed} })
		got, err := commonpamrecords.RefreshJitSettings(context.Background(), am, "rec-uid", types.StringValue("cfg"), existing)
		closeFn()
		if err != nil || got == nil || !got.ElevationExpiry.Equal(c.want) {
			t.Errorf("%s: got %+v (err %v), want %v", c.name, got, err, c.want)
		}
	}
}

func TestBuildPamJitCommands_ElevationExpiry(t *testing.T) {
	am, commands, closeFn := newJitApiManager(t, func(string) interface{} { return nil })
	defer closeFn()
	plan := &commonpamrecords.CommonPamSettingsJitResourceModel{
		Elevate: types.BoolValue(true), ElevationExpiry: types.StringValue("1d12h30m"),
	}
	if err := commonpamrecords.ApplyJitSettings(context.Background(), am, "rec-uid", "cfg", plan, nil); err != nil {
		t.Fatal(err)
	}
	want := `pam connection jit 'rec-uid' --configuration='cfg' --elevate true --elevation-expiry='1d12h30m'`
	if len(*commands) != 1 || (*commands)[0] != want {
		t.Errorf("got %q, want %q", *commands, want)
	}

	// Clearing only the expiry needs a --remove first: the command cannot unset a single value.
	*commands = nil
	state := plan
	cleared := &commonpamrecords.CommonPamSettingsJitResourceModel{Elevate: types.BoolValue(true)}
	if err := commonpamrecords.ApplyJitSettings(context.Background(), am, "rec-uid", "cfg", cleared, state); err != nil {
		t.Fatal(err)
	}
	if len(*commands) != 2 || (*commands)[0] != `pam connection jit 'rec-uid' --configuration='cfg' --remove` ||
		(*commands)[1] != `pam connection jit 'rec-uid' --configuration='cfg' --elevate true` {
		t.Errorf("unexpected commands %q", *commands)
	}
}
