// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamcloud

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type urlValidator struct{}

// URLValidator requires an absolute http or https URL with a host, such as
// https://console.aws.amazon.com. The URL is what the cloud console opens, so a
// value without a scheme or host cannot work.
func URLValidator() validator.String { return urlValidator{} }

func (urlValidator) Description(_ context.Context) string {
	return "url must be an absolute http:// or https:// URL with a host, for example https://console.aws.amazon.com."
}

func (v urlValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v urlValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueString()
	if strings.TrimSpace(value) == "" {
		return // reported by the minimum length validator
	}
	invalid := func(reason string) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid URL",
			fmt.Sprintf("%s %s Got %q.", v.Description(ctx), reason, value))
	}
	if value != strings.TrimSpace(value) || strings.ContainsAny(value, " \t\r\n") {
		invalid("It must not contain spaces.")
		return
	}
	parsed, err := url.Parse(value)
	if err != nil {
		invalid("It cannot be parsed: " + err.Error() + ".")
		return
	}
	if scheme := strings.ToLower(parsed.Scheme); scheme != "http" && scheme != "https" {
		invalid("The scheme must be http or https.")
		return
	}
	if parsed.Hostname() == "" {
		invalid("It has no host.")
	}
}

type keeperAiRequiresRecordingValidator struct{}

// KeeperAiRequiresRecordingValidator, on pam_settings, requires keeper_ai.enabled = true
// to come with a connection that has remote_browser_isolation and
// connections_recording set to true: KeeperAI analyses recorded sessions, so it
// is off unless the session is recorded. A cloud record has graphical
// recording only, so there are no typescript or key recording settings to check.
func KeeperAiRequiresRecordingValidator() validator.Object {
	return keeperAiRequiresRecordingValidator{}
}

func (keeperAiRequiresRecordingValidator) Description(_ context.Context) string {
	return "keeper_ai.enabled = true requires connection.remote_browser_isolation = true and connection.connections_recording = true."
}

func (v keeperAiRequiresRecordingValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v keeperAiRequiresRecordingValidator) ValidateObject(_ context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	attrs := req.ConfigValue.Attributes()
	ai, ok := attrs["keeper_ai"].(types.Object)
	if !ok || ai.IsNull() || ai.IsUnknown() {
		return
	}
	enabled, ok := ai.Attributes()["enabled"].(types.Bool)
	if !ok || enabled.IsNull() || enabled.IsUnknown() || !enabled.ValueBool() {
		return
	}
	path := req.Path.AtName("keeper_ai").AtName("enabled")
	fail := func(detail string) {
		resp.Diagnostics.AddAttributeError(path, "KeeperAI Requires Session Recording", detail)
	}

	conn, ok := attrs["connection"].(types.Object)
	if !ok || conn.IsNull() {
		fail("keeper_ai.enabled = true requires a connection block with remote_browser_isolation = true and connections_recording = true.")
		return
	}
	if conn.IsUnknown() {
		return
	}
	for _, name := range []string{"remote_browser_isolation", "connections_recording"} {
		value, ok := conn.Attributes()[name].(types.Bool)
		if !ok || value.IsUnknown() {
			continue
		}
		if value.IsNull() || !value.ValueBool() {
			fail(fmt.Sprintf("keeper_ai.enabled = true requires connection.%s = true.", name))
			return
		}
	}
}
