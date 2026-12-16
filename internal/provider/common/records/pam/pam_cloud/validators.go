// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamcloud

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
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
