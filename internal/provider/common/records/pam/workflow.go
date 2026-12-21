// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamrecords

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/api"
	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// PAM workflows (access requests with approvals, check-out and time limits)
// are stored by the Keeper router, not in the record or the PAM DAG. They are
// managed with `pam workflow`:
//
//	pam workflow create|update|delete|read '<uid>' ... --format json
//	pam workflow add-approver|remove-approver '<uid>' --user=<email>|--team=<uid> ...
//
// Commander behaviour the provider works around (verified on 18.1.11):
//   - create fails if a workflow exists; create with approvals > 0 needs an
//     approver, and a failed approver leaves a half-created workflow behind.
//     The provider creates with 0 approvals, adds approvers, then sets the
//     approval count, and deletes the workflow if any step fails.
//   - update cannot clear allowed days or the time range, so clearing either
//     deletes and recreates the workflow.
//   - re-adding an existing approver with different escalation is a no-op, so
//     a changed approver is removed and added again.
//   - read reports durations in their largest whole unit ("90m" reads as
//     "1 hour"); a configured duration is kept when it formats the same.
//   - the time zone cannot be set: Commander uses the local zone of the host
//     running it (Service Mode reported Etc/UTC), exposed read-only.

// PamWorkflowModel maps the workflow block/attribute.
type PamWorkflowModel struct {
	CheckoutNeeded        types.Bool                       `tfsdk:"checkout_needed"`
	StartAccessOnApproval types.Bool                       `tfsdk:"start_access_on_approval"`
	RequireMfa            types.Bool                       `tfsdk:"require_mfa"`
	AccessDuration        types.String                     `tfsdk:"access_duration"`
	AllowedDays           types.Set                        `tfsdk:"allowed_days"`
	TimeRange             types.String                     `tfsdk:"time_range"`
	Timezone              types.String                     `tfsdk:"timezone"`
	RequestApproval       *PamWorkflowRequestApprovalModel `tfsdk:"request_approval"`
}

// PamWorkflowRequestApprovalModel maps workflow.request_approval: what a user
// must provide, and who must approve, to get access. Leaving it out means no
// approval, reason or ticket is required.
type PamWorkflowRequestApprovalModel struct {
	ApprovalsNeeded types.Int32                `tfsdk:"approvals_needed"`
	RequireReason   types.Bool                 `tfsdk:"require_reason"`
	RequireTicket   types.Bool                 `tfsdk:"require_ticket"`
	Approvers       []PamWorkflowApproverModel `tfsdk:"approvers"`
}

// approvalsNeeded returns request_approval.approvals_needed, or 0 without it.
func (m *PamWorkflowModel) approvalsNeeded() int32 {
	if m.RequestApproval == nil || !isSet(m.RequestApproval.ApprovalsNeeded) {
		return 0
	}
	return m.RequestApproval.ApprovalsNeeded.ValueInt32()
}

func (m *PamWorkflowModel) requireReason() types.Bool {
	if m.RequestApproval == nil {
		return types.BoolNull()
	}
	return m.RequestApproval.RequireReason
}

func (m *PamWorkflowModel) requireTicket() types.Bool {
	if m.RequestApproval == nil {
		return types.BoolNull()
	}
	return m.RequestApproval.RequireTicket
}

func (m *PamWorkflowModel) approvers() []PamWorkflowApproverModel {
	if m.RequestApproval == nil {
		return nil
	}
	return m.RequestApproval.Approvers
}

// PamWorkflowApproverModel maps one workflow approver.
type PamWorkflowApproverModel struct {
	User            types.String `tfsdk:"user"`
	Team            types.String `tfsdk:"team"`
	Escalation      types.Bool   `tfsdk:"escalation"`
	EscalationAfter types.String `tfsdk:"escalation_after"`
}

// workflowDays lists the allowed day tokens in week order.
var workflowDays = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

var (
	workflowDurationPattern  = regexp.MustCompile(`^([1-9][0-9]*)([mhd])$`)
	workflowTimeRangePattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]-([01][0-9]|2[0-3]):[0-5][0-9]$`)
)

const workflowDefaultDuration = "1d"

// ---------------------------------------------------------------------------
// Schema
// ---------------------------------------------------------------------------

func workflowResourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"checkout_needed":          workflowBoolAttribute(PamWorkflowCheckoutNeededDescription, PamWorkflowCheckoutNeededMarkdownDescription),
		"start_access_on_approval": workflowBoolAttribute(PamWorkflowStartAccessOnApprovalDescription, PamWorkflowStartAccessOnApprovalMarkdownDescription),
		"require_mfa":              workflowBoolAttribute(PamWorkflowRequireMfaDescription, PamWorkflowRequireMfaMarkdownDescription),
		"access_duration": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             stringdefault.StaticString(workflowDefaultDuration),
			Description:         PamWorkflowAccessDurationDescription,
			MarkdownDescription: PamWorkflowAccessDurationMarkdownDescription,
			Validators:          []validator.String{WorkflowDurationValidator("access_duration"), WorkflowMaxDigitsValidator("access_duration", workflowAccessDurationMaxDigits)},
		},
		"allowed_days": schema.SetAttribute{
			Optional:            true,
			ElementType:         types.StringType,
			Description:         PamWorkflowAllowedDaysDescription,
			MarkdownDescription: PamWorkflowAllowedDaysMarkdownDescription,
			Validators:          []validator.Set{utils.SetNotEmptyValidator("Allowed Days"), WorkflowDaysValidator()},
		},
		"time_range": schema.StringAttribute{
			Optional:            true,
			Description:         PamWorkflowTimeRangeDescription,
			MarkdownDescription: PamWorkflowTimeRangeMarkdownDescription,
			Validators:          []validator.String{WorkflowTimeRangeValidator()},
		},
		"timezone": schema.StringAttribute{
			Computed:            true,
			Description:         PamWorkflowTimezoneDescription,
			MarkdownDescription: PamWorkflowTimezoneMarkdownDescription,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
	}
}

// workflowRequestApprovalAttributes returns the attributes of workflow.request_approval.
func workflowRequestApprovalAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		// Optional in the schema: a Required attribute inside a SingleNestedBlock
		// is enforced even when the block is absent. WorkflowApproversRequiredValidator
		// requires it whenever request_approval is configured.
		"approvals_needed": schema.Int32Attribute{
			Optional:            true,
			Description:         PamWorkflowApprovalsNeededDescription,
			MarkdownDescription: PamWorkflowApprovalsNeededMarkdownDescription,
			Validators:          []validator.Int32{utils.Int32NonNegativeValidator("Approvals Needed", false)},
		},
		"require_reason": workflowBoolAttribute(PamWorkflowRequireReasonDescription, PamWorkflowRequireReasonMarkdownDescription),
		"require_ticket": workflowBoolAttribute(PamWorkflowRequireTicketDescription, PamWorkflowRequireTicketMarkdownDescription),
		"approvers": schema.SetNestedAttribute{
			Optional:            true,
			Description:         PamWorkflowApproversDescription,
			MarkdownDescription: PamWorkflowApproversMarkdownDescription,
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"user": schema.StringAttribute{
						Optional:            true,
						Description:         PamWorkflowApproverUserDescription,
						MarkdownDescription: PamWorkflowApproverUserMarkdownDescription,
						Validators:          []validator.String{utils.StringMinLengthValidator("Approver User", 1, true)},
					},
					"team": schema.StringAttribute{
						Optional:            true,
						Description:         PamWorkflowApproverTeamDescription,
						MarkdownDescription: PamWorkflowApproverTeamMarkdownDescription,
						Validators:          []validator.String{utils.StringMinLengthValidator("Approver Team", 1, true)},
					},
					"escalation": schema.BoolAttribute{
						Optional:            true,
						Description:         PamWorkflowApproverEscalationDescription,
						MarkdownDescription: PamWorkflowApproverEscalationMarkdownDescription,
					},
					"escalation_after": schema.StringAttribute{
						Optional:            true,
						Description:         PamWorkflowApproverEscalationAfterDescription,
						MarkdownDescription: PamWorkflowApproverEscalationAfterMarkdownDescription,
						Validators:          []validator.String{WorkflowDurationValidator("escalation_after")},
					},
				},
				Validators: []validator.Object{WorkflowApproverValidator()},
			},
		},
	}
}

func workflowBoolAttribute(description, markdown string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Optional:            true,
		Computed:            true,
		Default:             booldefault.StaticBool(false),
		Description:         description,
		MarkdownDescription: markdown,
	}
}

// CommonPamSettingsWorkflowBlock returns the pam_settings.workflow block used
// by PAM Machine, PAM Database and PAM Directory records.
func CommonPamSettingsWorkflowBlock() schema.SingleNestedBlock {
	return schema.SingleNestedBlock{
		Description:         PamWorkflowDescription,
		MarkdownDescription: PamWorkflowMarkdownDescription,
		Attributes:          workflowResourceAttributes(),
		Blocks: map[string]schema.Block{
			"request_approval": schema.SingleNestedBlock{
				Description:         PamWorkflowRequestApprovalDescription,
				MarkdownDescription: PamWorkflowRequestApprovalMarkdownDescription,
				Attributes:          workflowRequestApprovalAttributes(),
				Validators:          []validator.Object{WorkflowApproversRequiredValidator()},
			},
		},
	}
}

// PamWorkflowAttribute returns the workflow attribute used inside
// pam_remote_browser_settings, which uses nested attributes, not blocks.
func PamWorkflowAttribute() schema.SingleNestedAttribute {
	attrs := workflowResourceAttributes()
	attrs["request_approval"] = schema.SingleNestedAttribute{
		Optional:            true,
		Description:         PamWorkflowRequestApprovalDescription,
		MarkdownDescription: PamWorkflowRequestApprovalMarkdownDescription,
		Attributes:          workflowRequestApprovalAttributes(),
		Validators:          []validator.Object{WorkflowApproversRequiredValidator()},
	}
	return schema.SingleNestedAttribute{
		Optional:            true,
		Description:         PamWorkflowDescription,
		MarkdownDescription: PamWorkflowMarkdownDescription,
		Attributes:          attrs,
	}
}

// PamWorkflowDataSourceAttribute returns the computed workflow attribute for data sources.
func PamWorkflowDataSourceAttribute() dschema.SingleNestedAttribute {
	str := func(d, m string) dschema.StringAttribute {
		return dschema.StringAttribute{Computed: true, Description: d, MarkdownDescription: m}
	}
	boolean := func(d, m string) dschema.BoolAttribute {
		return dschema.BoolAttribute{Computed: true, Description: d, MarkdownDescription: m}
	}
	return dschema.SingleNestedAttribute{
		Computed:            true,
		Description:         PamWorkflowDescription,
		MarkdownDescription: PamWorkflowMarkdownDescription,
		Attributes: map[string]dschema.Attribute{
			"checkout_needed":          boolean(PamWorkflowCheckoutNeededDescription, PamWorkflowCheckoutNeededMarkdownDescription),
			"start_access_on_approval": boolean(PamWorkflowStartAccessOnApprovalDescription, PamWorkflowStartAccessOnApprovalMarkdownDescription),
			"require_mfa":              boolean(PamWorkflowRequireMfaDescription, PamWorkflowRequireMfaMarkdownDescription),
			"access_duration":          str(PamWorkflowAccessDurationDescription, PamWorkflowAccessDurationMarkdownDescription),
			"allowed_days":             dschema.SetAttribute{Computed: true, ElementType: types.StringType, Description: PamWorkflowAllowedDaysDescription, MarkdownDescription: PamWorkflowAllowedDaysMarkdownDescription},
			"time_range":               str(PamWorkflowTimeRangeDescription, PamWorkflowTimeRangeMarkdownDescription),
			"timezone":                 str(PamWorkflowTimezoneDescription, PamWorkflowTimezoneMarkdownDescription),
			"request_approval": dschema.SingleNestedAttribute{
				Computed:            true,
				Description:         PamWorkflowRequestApprovalDescription,
				MarkdownDescription: PamWorkflowRequestApprovalMarkdownDescription,
				Attributes: map[string]dschema.Attribute{
					"approvals_needed": dschema.Int32Attribute{Computed: true, Description: PamWorkflowApprovalsNeededDescription, MarkdownDescription: PamWorkflowApprovalsNeededMarkdownDescription},
					"require_reason":   boolean(PamWorkflowRequireReasonDescription, PamWorkflowRequireReasonMarkdownDescription),
					"require_ticket":   boolean(PamWorkflowRequireTicketDescription, PamWorkflowRequireTicketMarkdownDescription),
					"approvers": dschema.SetNestedAttribute{
						Computed:            true,
						Description:         PamWorkflowApproversDescription,
						MarkdownDescription: PamWorkflowApproversMarkdownDescription,
						NestedObject: dschema.NestedAttributeObject{
							Attributes: map[string]dschema.Attribute{
								"user":             str(PamWorkflowApproverUserDescription, PamWorkflowApproverUserMarkdownDescription),
								"team":             str(PamWorkflowApproverTeamDescription, PamWorkflowApproverTeamMarkdownDescription),
								"escalation":       boolean(PamWorkflowApproverEscalationDescription, PamWorkflowApproverEscalationMarkdownDescription),
								"escalation_after": str(PamWorkflowApproverEscalationAfterDescription, PamWorkflowApproverEscalationAfterMarkdownDescription),
							},
						},
					},
				},
			},
		},
	}
}

// ---------------------------------------------------------------------------
// Validators
// ---------------------------------------------------------------------------

type workflowDurationValidator struct{ name string }

// WorkflowDurationValidator accepts what Commander accepts: a positive whole
// number followed by m, h or d.
func WorkflowDurationValidator(name string) workflowDurationValidator {
	return workflowDurationValidator{name: name}
}

func (v workflowDurationValidator) Description(_ context.Context) string {
	return v.name + " must be a positive number followed by m, h or d (for example 30m, 2h, 1d)."
}

func (v workflowDurationValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v workflowDurationValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if !workflowDurationPattern.MatchString(req.ConfigValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid Workflow Duration",
			fmt.Sprintf("%s Got %q.", v.Description(ctx), req.ConfigValue.ValueString()))
	}
}

// workflowAccessDurationMaxDigits is the most digits access_duration may have
// before its unit: 99m, 99h and 99d at most.
const workflowAccessDurationMaxDigits = 2

type workflowMaxDigitsValidator struct {
	name      string
	maxDigits int
}

// WorkflowMaxDigitsValidator limits the number before the unit of a duration
// ("30m", "2h", "1d") to maxDigits digits.
func WorkflowMaxDigitsValidator(name string, maxDigits int) workflowMaxDigitsValidator {
	return workflowMaxDigitsValidator{name: name, maxDigits: maxDigits}
}

func (v workflowMaxDigitsValidator) Description(_ context.Context) string {
	return fmt.Sprintf("%s may have at most %d digits before the unit (m, h or d), for example 30m, 2h or 99d.", v.name, v.maxDigits)
}

func (v workflowMaxDigitsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v workflowMaxDigitsValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := strings.TrimSpace(req.ConfigValue.ValueString())
	// A value that is not a duration at all is reported by WorkflowDurationValidator.
	m := workflowDurationPattern.FindStringSubmatch(value)
	if m == nil {
		return
	}
	if len(strings.TrimLeft(m[1], "0")) > v.maxDigits {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid Workflow Duration",
			fmt.Sprintf("%s Got %q.", v.Description(ctx), req.ConfigValue.ValueString()))
	}
}

type workflowTimeRangeValidator struct{}

// WorkflowTimeRangeValidator accepts HH:MM-HH:MM in 24-hour time.
func WorkflowTimeRangeValidator() workflowTimeRangeValidator { return workflowTimeRangeValidator{} }

func (v workflowTimeRangeValidator) Description(_ context.Context) string {
	return "time_range must be HH:MM-HH:MM in 24-hour time (for example 09:00-17:00)."
}

func (v workflowTimeRangeValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v workflowTimeRangeValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if !workflowTimeRangePattern.MatchString(req.ConfigValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid Workflow Time Range",
			fmt.Sprintf("%s Got %q.", v.Description(ctx), req.ConfigValue.ValueString()))
	}
}

type workflowDaysValidator struct{}

// WorkflowDaysValidator accepts the three-letter lowercase day tokens.
func WorkflowDaysValidator() workflowDaysValidator { return workflowDaysValidator{} }

func (v workflowDaysValidator) Description(_ context.Context) string {
	return "allowed_days entries must be one of: " + strings.Join(workflowDays, ", ") + "."
}

func (v workflowDaysValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v workflowDaysValidator) ValidateSet(ctx context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	for _, e := range req.ConfigValue.Elements() {
		s, ok := e.(types.String)
		if !ok || s.IsUnknown() {
			continue
		}
		if !containsString(workflowDays, s.ValueString()) {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid Workflow Day",
				fmt.Sprintf("%s Got %q.", v.Description(ctx), s.ValueString()))
		}
	}
}

// workflowTeamUIDPattern matches a Keeper UID (22 URL-safe base64 characters).
var workflowTeamUIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

type workflowApproverValidator struct{}

// WorkflowApproverValidator requires exactly one of user or team, and
// escalation = true when escalation_after is set.
func WorkflowApproverValidator() workflowApproverValidator { return workflowApproverValidator{} }

func (v workflowApproverValidator) Description(_ context.Context) string {
	return "each approver needs exactly one of user or team; escalation_after requires escalation = true."
}

func (v workflowApproverValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v workflowApproverValidator) ValidateObject(_ context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	attrs := req.ConfigValue.Attributes()
	user, _ := attrs["user"].(types.String)
	team, _ := attrs["team"].(types.String)
	if user.IsUnknown() || team.IsUnknown() {
		return
	}
	if user.IsNull() == team.IsNull() {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid Workflow Approver",
			"Each approver needs exactly one of user (email) or team (team UID).")
	}
	// Commander adds a team by name or UID but reads it back by UID only, so a
	// name could never match what is read after the apply.
	if !team.IsNull() && !workflowTeamUIDPattern.MatchString(team.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path.AtName("team"), "Invalid Workflow Approver Team",
			fmt.Sprintf("team must be the team UID (22 characters), not the team name %q: Commander reports teams by UID. "+
				"Find it with `enterprise-info --teams`, which lists each team UID next to its name.", team.ValueString()))
	}
	escalation, _ := attrs["escalation"].(types.Bool)
	after, _ := attrs["escalation_after"].(types.String)
	if !after.IsNull() && !after.IsUnknown() && !escalation.IsUnknown() && (escalation.IsNull() || !escalation.ValueBool()) {
		resp.Diagnostics.AddAttributeError(req.Path.AtName("escalation_after"), "Invalid Workflow Approver",
			"escalation_after requires escalation = true.")
	}
}

type workflowApproversRequiredValidator struct{}

// WorkflowApproversRequiredValidator, on workflow.request_approval, requires
// approvals_needed, and at least one approver when it is greater than 0, as
// Commander does.
func WorkflowApproversRequiredValidator() workflowApproversRequiredValidator {
	return workflowApproversRequiredValidator{}
}

func (v workflowApproversRequiredValidator) Description(_ context.Context) string {
	return "approvals_needed is required; greater than 0 requires at least one approver."
}

func (v workflowApproversRequiredValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v workflowApproversRequiredValidator) ValidateObject(_ context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	attrs := req.ConfigValue.Attributes()
	needed, _ := attrs["approvals_needed"].(types.Int32)
	approvers, _ := attrs["approvers"].(types.Set)
	if needed.IsNull() {
		resp.Diagnostics.AddAttributeError(req.Path.AtName("approvals_needed"), "Missing Required Workflow Attribute",
			"approvals_needed is required when request_approval is configured. Use 0, or remove request_approval, for a workflow without approvals.")
		return
	}
	if needed.IsUnknown() || needed.ValueInt32() <= 0 || approvers.IsUnknown() {
		return
	}
	if approvers.IsNull() || len(approvers.Elements()) == 0 {
		resp.Diagnostics.AddAttributeError(req.Path.AtName("approvers"), "Missing Workflow Approvers",
			"approvals_needed greater than 0 requires at least one approver.")
	}
}

// ---------------------------------------------------------------------------
// Durations and days
// ---------------------------------------------------------------------------

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// parseWorkflowDuration returns the milliseconds of a "<n><m|h|d>" value.
func parseWorkflowDuration(s string) (int64, bool) {
	m := workflowDurationPattern.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return 0, false
	}
	factor := map[string]int64{"m": 60_000, "h": 3_600_000, "d": 86_400_000}[m[2]]
	return n * factor, true
}

// formatWorkflowDuration mirrors Commander's WorkflowFormatter.format_duration:
// the largest whole unit only.
func formatWorkflowDuration(ms int64) string {
	seconds := ms / 1000
	minutes, hours := seconds/60, seconds/3600
	days := hours / 24
	unit := func(n int64, name string) string {
		if n == 1 {
			return fmt.Sprintf("%d %s", n, name)
		}
		return fmt.Sprintf("%d %ss", n, name)
	}
	switch {
	case days > 0:
		return unit(days, "day")
	case hours > 0:
		return unit(hours, "hour")
	case minutes > 0:
		return unit(minutes, "minute")
	}
	return unit(seconds, "second")
}

// canonicalWorkflowDuration turns Commander's "2 hours" into "2h". Values it
// cannot convert (e.g. seconds) are returned unchanged so they show as drift.
func canonicalWorkflowDuration(remote string) string {
	fields := strings.Fields(remote)
	if len(fields) != 2 {
		return remote
	}
	unit := strings.TrimSuffix(fields[1], "s")
	suffix := map[string]string{"minute": "m", "hour": "h", "day": "d"}[unit]
	if suffix == "" {
		return remote
	}
	return fields[0] + suffix
}

// workflowDurationFromRead keeps the configured duration when it formats the
// same as Commander's reported one, so "90m" does not drift to "1h".
func workflowDurationFromRead(remote string, existing types.String) types.String {
	if remote == "" {
		return types.StringNull()
	}
	if !existing.IsNull() && !existing.IsUnknown() {
		if ms, ok := parseWorkflowDuration(existing.ValueString()); ok && formatWorkflowDuration(ms) == remote {
			return existing
		}
	}
	return types.StringValue(canonicalWorkflowDuration(remote))
}

func setStringValues(s types.Set) []string {
	var out []string
	if s.IsNull() || s.IsUnknown() {
		return out
	}
	for _, e := range s.Elements() {
		if v, ok := e.(types.String); ok && !v.IsNull() && !v.IsUnknown() {
			out = append(out, v.ValueString())
		}
	}
	return out
}

// sortedDays returns the set's days in week order.
func sortedDays(s types.Set) []string {
	have := map[string]bool{}
	for _, d := range setStringValues(s) {
		have[d] = true
	}
	var out []string
	for _, d := range workflowDays {
		if have[d] {
			out = append(out, d)
		}
	}
	return out
}

func daysSet(days []string) types.Set {
	if len(days) == 0 {
		return types.SetNull(types.StringType)
	}
	elems := make([]attr.Value, 0, len(days))
	for _, d := range days {
		elems = append(elems, types.StringValue(d))
	}
	return types.SetValueMust(types.StringType, elems)
}

// ---------------------------------------------------------------------------
// Change detection
// ---------------------------------------------------------------------------

func approverKey(a PamWorkflowApproverModel) string {
	if !a.Team.IsNull() && !a.Team.IsUnknown() {
		return "team:" + a.Team.ValueString()
	}
	return "user:" + strings.ToLower(a.User.ValueString())
}

func boolValue(v types.Bool) bool {
	return !v.IsNull() && !v.IsUnknown() && v.ValueBool()
}

func approverEscalationAfterMs(a PamWorkflowApproverModel) int64 {
	if a.EscalationAfter.IsNull() || a.EscalationAfter.IsUnknown() {
		return 0
	}
	ms, _ := parseWorkflowDuration(a.EscalationAfter.ValueString())
	return ms
}

func approverEqual(a, b PamWorkflowApproverModel) bool {
	return boolValue(a.Escalation) == boolValue(b.Escalation) && approverEscalationAfterMs(a) == approverEscalationAfterMs(b)
}

func approverMap(list []PamWorkflowApproverModel) map[string]PamWorkflowApproverModel {
	out := map[string]PamWorkflowApproverModel{}
	for _, a := range list {
		out[approverKey(a)] = a
	}
	return out
}

func durationMs(v types.String) int64 {
	s := workflowDefaultDuration
	if !v.IsNull() && !v.IsUnknown() {
		s = v.ValueString()
	}
	ms, _ := parseWorkflowDuration(s)
	return ms
}

func workflowParamsEqual(p, s *PamWorkflowModel) bool {
	return p.approvalsNeeded() == s.approvalsNeeded() &&
		boolValue(p.CheckoutNeeded) == boolValue(s.CheckoutNeeded) &&
		boolValue(p.StartAccessOnApproval) == boolValue(s.StartAccessOnApproval) &&
		boolValue(p.requireReason()) == boolValue(s.requireReason()) &&
		boolValue(p.requireTicket()) == boolValue(s.requireTicket()) &&
		boolValue(p.RequireMfa) == boolValue(s.RequireMfa) &&
		durationMs(p.AccessDuration) == durationMs(s.AccessDuration) &&
		strings.Join(sortedDays(p.AllowedDays), ",") == strings.Join(sortedDays(s.AllowedDays), ",") &&
		p.TimeRange.Equal(s.TimeRange)
}

func workflowApproversEqual(p, s *PamWorkflowModel) bool {
	pm, sm := approverMap(p.approvers()), approverMap(s.approvers())
	if len(pm) != len(sm) {
		return false
	}
	for k, a := range pm {
		b, ok := sm[k]
		if !ok || !approverEqual(a, b) {
			return false
		}
	}
	return true
}

// WorkflowNeedsApply reports whether the plan's workflow differs from state.
func WorkflowNeedsApply(plan, state *PamWorkflowModel) bool {
	switch {
	case plan == nil && state == nil:
		return false
	case plan == nil || state == nil:
		return true
	}
	return !workflowParamsEqual(plan, state) || !workflowApproversEqual(plan, state)
}

// ---------------------------------------------------------------------------
// Commands
// ---------------------------------------------------------------------------

func workflowCommand(verb, recordUID string, flags ...string) string {
	parts := append([]string{utils.CmdPamWorkflow, verb, fmt.Sprintf("'%s'", recordUID)}, flags...)
	return strings.Join(append(parts, utils.FlagFormatJSON), " ")
}

// workflowCreateCommand creates the workflow with 0 approvals; approvers and
// the approval count are applied afterwards.
func workflowCreateCommand(recordUID string, p *PamWorkflowModel) string {
	flags := []string{"--approvals-needed 0"}
	for flag, v := range map[string]types.Bool{
		"--checkout": p.CheckoutNeeded, "--start-on-approval": p.StartAccessOnApproval,
		"--require-reason": p.requireReason(), "--require-ticket": p.requireTicket(), "--require-mfa": p.RequireMfa,
	} {
		if boolValue(v) {
			flags = append(flags, flag)
		}
	}
	sort.Strings(flags[1:])
	flags = append(flags, utils.FlagArg("--duration", durationString(p.AccessDuration)))
	if days := sortedDays(p.AllowedDays); len(days) > 0 {
		flags = append(flags, utils.FlagArg("--allowed-days", strings.Join(days, ",")))
	}
	if !p.TimeRange.IsNull() && !p.TimeRange.IsUnknown() {
		flags = append(flags, utils.FlagArg("--time-range", p.TimeRange.ValueString()))
	}
	return workflowCommand("create", recordUID, flags...)
}

func durationString(v types.String) string {
	if v.IsNull() || v.IsUnknown() {
		return workflowDefaultDuration
	}
	return v.ValueString()
}

// workflowUpdateFlags returns the update flags for the parameters that changed
// from state to plan (all parameters when state is nil).
func workflowUpdateFlags(p, s *PamWorkflowModel) []string {
	var flags []string
	if s == nil || p.approvalsNeeded() != s.approvalsNeeded() {
		flags = append(flags, fmt.Sprintf("--approvals-needed %d", p.approvalsNeeded()))
	}
	for _, b := range []struct {
		flag  string
		value func(*PamWorkflowModel) types.Bool
	}{
		{"--checkout", func(m *PamWorkflowModel) types.Bool { return m.CheckoutNeeded }},
		{"--start-on-approval", func(m *PamWorkflowModel) types.Bool { return m.StartAccessOnApproval }},
		{"--require-reason", func(m *PamWorkflowModel) types.Bool { return m.requireReason() }},
		{"--require-ticket", func(m *PamWorkflowModel) types.Bool { return m.requireTicket() }},
		{"--require-mfa", func(m *PamWorkflowModel) types.Bool { return m.RequireMfa }},
	} {
		if s == nil || boolValue(b.value(p)) != boolValue(b.value(s)) {
			flags = append(flags, fmt.Sprintf("%s %t", b.flag, boolValue(b.value(p))))
		}
	}
	if s == nil || durationMs(p.AccessDuration) != durationMs(s.AccessDuration) {
		flags = append(flags, utils.FlagArg("--duration", durationString(p.AccessDuration)))
	}
	if days := sortedDays(p.AllowedDays); len(days) > 0 && (s == nil || strings.Join(days, ",") != strings.Join(sortedDays(s.AllowedDays), ",")) {
		flags = append(flags, utils.FlagArg("--allowed-days", strings.Join(days, ",")))
	}
	if !p.TimeRange.IsNull() && !p.TimeRange.IsUnknown() && (s == nil || !p.TimeRange.Equal(s.TimeRange)) {
		flags = append(flags, utils.FlagArg("--time-range", p.TimeRange.ValueString()))
	}
	return flags
}

func approverFlag(a PamWorkflowApproverModel) string {
	if !a.Team.IsNull() && !a.Team.IsUnknown() {
		return utils.FlagArg("--team", a.Team.ValueString())
	}
	return utils.FlagArg("--user", a.User.ValueString())
}

func workflowAddApproverCommand(recordUID string, a PamWorkflowApproverModel) string {
	flags := []string{approverFlag(a)}
	if boolValue(a.Escalation) {
		flags = append(flags, "--escalation")
		if !a.EscalationAfter.IsNull() && !a.EscalationAfter.IsUnknown() {
			flags = append(flags, utils.FlagArg("--escalation-after", a.EscalationAfter.ValueString()))
		}
	}
	return workflowCommand("add-approver", recordUID, flags...)
}

func workflowRemoveApproverCommand(recordUID string, a PamWorkflowApproverModel) string {
	return workflowCommand("remove-approver", recordUID, approverFlag(a))
}

func sortedApprovers(m map[string]PamWorkflowApproverModel) []PamWorkflowApproverModel {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]PamWorkflowApproverModel, 0, len(keys))
	for _, k := range keys {
		out = append(out, m[k])
	}
	return out
}

// workflowCreateCommands returns the commands that create plan from scratch.
func workflowCreateCommands(recordUID string, p *PamWorkflowModel) []string {
	commands := []string{workflowCreateCommand(recordUID, p)}
	for _, a := range sortedApprovers(approverMap(p.approvers())) {
		commands = append(commands, workflowAddApproverCommand(recordUID, a))
	}
	if p.approvalsNeeded() > 0 {
		commands = append(commands, workflowCommand("update", recordUID, fmt.Sprintf("--approvals-needed %d", p.approvalsNeeded())))
	}
	return commands
}

// workflowNeedsRecreate reports whether plan clears allowed days or the time
// range that state has, which `pam workflow update` cannot do.
func workflowNeedsRecreate(p, s *PamWorkflowModel) bool {
	clearsDays := len(sortedDays(s.AllowedDays)) > 0 && len(sortedDays(p.AllowedDays)) == 0
	clearsRange := !s.TimeRange.IsNull() && (p.TimeRange.IsNull() || p.TimeRange.IsUnknown())
	return clearsDays || clearsRange
}

// workflowUpdateCommands returns the commands that move an existing workflow
// from state to plan: remove deleted/changed approvers, add new/changed ones,
// then update the changed parameters.
func workflowUpdateCommands(recordUID string, p, s *PamWorkflowModel) []string {
	var commands []string
	pm, sm := approverMap(p.approvers()), approverMap(s.approvers())
	remove, add := map[string]PamWorkflowApproverModel{}, map[string]PamWorkflowApproverModel{}
	for k, a := range sm {
		if b, ok := pm[k]; !ok || !approverEqual(a, b) {
			remove[k] = a
		}
	}
	for k, a := range pm {
		if b, ok := sm[k]; !ok || !approverEqual(a, b) {
			add[k] = a
		}
	}
	for _, a := range sortedApprovers(remove) {
		commands = append(commands, workflowRemoveApproverCommand(recordUID, a))
	}
	for _, a := range sortedApprovers(add) {
		commands = append(commands, workflowAddApproverCommand(recordUID, a))
	}
	if flags := workflowUpdateFlags(p, s); len(flags) > 0 {
		commands = append(commands, workflowCommand("update", recordUID, flags...))
	}
	return commands
}

// ---------------------------------------------------------------------------
// Apply and read
// ---------------------------------------------------------------------------

// ApplyWorkflow moves the record's workflow from state to plan, then reads it
// back. On success it updates *plan in place with the values Commander stored
// (e.g. the computed timezone), so callers can save plan as state. When plan is
// nil the workflow is deleted.
func ApplyWorkflow(ctx context.Context, apiManager *api.ApiManager, recordUID string, plan, state *PamWorkflowModel) error {
	if !WorkflowNeedsApply(plan, state) {
		if plan != nil && state != nil && (plan.Timezone.IsNull() || plan.Timezone.IsUnknown()) {
			plan.Timezone = state.Timezone
		}
		return nil
	}
	run := func(commands []string) error {
		for _, c := range commands {
			if _, err := apiManager.ExecuteCommand(ctx, c, utils.ErrSummaryApplyPamWorkflowFailed); err != nil {
				return err
			}
		}
		return nil
	}
	deleteCommand := workflowCommand("delete", recordUID)

	switch {
	case plan == nil:
		return run([]string{deleteCommand})
	case state == nil:
		if err := run(workflowCreateCommands(recordUID, plan)); err != nil {
			return workflowRollback(ctx, apiManager, deleteCommand, err)
		}
	case workflowNeedsRecreate(plan, state):
		if err := run([]string{deleteCommand}); err != nil {
			return err
		}
		if err := run(workflowCreateCommands(recordUID, plan)); err != nil {
			return workflowRollback(ctx, apiManager, deleteCommand, err)
		}
	default:
		if err := run(workflowUpdateCommands(recordUID, plan, state)); err != nil {
			return err
		}
	}

	stored, err := readWorkflow(ctx, apiManager, recordUID)
	if err != nil {
		return err
	}
	if stored == nil {
		return fmt.Errorf("commander did not store the workflow for record %s; check that the account has the 'Can manage workflow settings' enforcement", recordUID)
	}
	*plan = *workflowFromRead(stored, plan)
	return nil
}

// workflowRollback deletes a partly created workflow so a retry can create it
// again, and returns the original error.
func workflowRollback(ctx context.Context, apiManager *api.ApiManager, deleteCommand string, cause error) error {
	if _, err := apiManager.ExecuteCommand(ctx, deleteCommand, utils.ErrSummaryApplyPamWorkflowFailed); err != nil {
		return fmt.Errorf("%w; removing the partly created workflow also failed: %v", cause, err)
	}
	return cause
}

type workflowReadResponse struct {
	Status     string `json:"status"`
	Parameters *struct {
		ApprovalsNeeded       int32  `json:"approvals_needed"`
		CheckoutNeeded        bool   `json:"checkout_needed"`
		StartAccessOnApproval bool   `json:"start_access_on_approval"`
		RequireReason         bool   `json:"require_reason"`
		RequireTicket         bool   `json:"require_ticket"`
		RequireMfa            bool   `json:"require_mfa"`
		AccessDuration        string `json:"access_duration"`
		AllowedTimes          *struct {
			AllowedDays []string `json:"allowed_days"`
			TimeRanges  []string `json:"time_ranges"`
			Timezone    string   `json:"timezone"`
		} `json:"allowed_times"`
	} `json:"parameters"`
	Approvers []struct {
		Escalation      bool   `json:"escalation"`
		EscalationAfter string `json:"escalation_after"`
		Type            string `json:"type"`
		Email           string `json:"email"`
		UserID          *int64 `json:"user_id"`
		TeamUID         string `json:"team_uid"`
	} `json:"approvers"`
}

// readWorkflow runs `pam workflow read --format json`. It returns (nil, nil)
// when the record has no workflow.
func readWorkflow(ctx context.Context, apiManager *api.ApiManager, recordUID string) (*workflowReadResponse, error) {
	resp, err := apiManager.ExecuteCommand(ctx, workflowCommand("read", recordUID), utils.ErrSummaryReadPamWorkflowFailed)
	if err != nil {
		return nil, err
	}
	if resp == nil || resp.Data == nil {
		return nil, nil
	}
	var out workflowReadResponse
	if err := utils.UnmarshalApiResponse(resp.Data, &out); err != nil {
		return nil, err
	}
	if out.Status == "no_workflow" || out.Parameters == nil {
		return nil, nil
	}
	return &out, nil
}

// workflowFromRead maps a read response onto the model, using existing (state
// or plan; nil for data sources) to keep the configured form of durations,
// approver identities and unset escalation flags.
func workflowFromRead(r *workflowReadResponse, existing *PamWorkflowModel) *PamWorkflowModel {
	p := r.Parameters
	existingDuration := types.StringNull()
	var existingApprovers map[string]PamWorkflowApproverModel
	if existing != nil {
		existingDuration = existing.AccessDuration
		existingApprovers = approverMap(existing.approvers())
	}
	approval := &PamWorkflowRequestApprovalModel{
		ApprovalsNeeded: types.Int32Value(p.ApprovalsNeeded),
		RequireReason:   types.BoolValue(p.RequireReason),
		RequireTicket:   types.BoolValue(p.RequireTicket),
	}
	out := &PamWorkflowModel{
		CheckoutNeeded:        types.BoolValue(p.CheckoutNeeded),
		StartAccessOnApproval: types.BoolValue(p.StartAccessOnApproval),
		RequireMfa:            types.BoolValue(p.RequireMfa),
		AccessDuration:        workflowDurationFromRead(p.AccessDuration, existingDuration),
		AllowedDays:           types.SetNull(types.StringType),
		TimeRange:             types.StringNull(),
		Timezone:              types.StringNull(),
	}
	if at := p.AllowedTimes; at != nil {
		var days []string
		for _, d := range at.AllowedDays {
			if token := strings.ToLower(d); len(token) >= 3 && containsString(workflowDays, token[:3]) {
				days = append(days, token[:3])
			}
		}
		out.AllowedDays = daysSet(days)
		if len(at.TimeRanges) > 0 {
			out.TimeRange = types.StringValue(at.TimeRanges[0])
		}
		out.Timezone = utils.StringOrNull(at.Timezone)
	}
	for _, a := range r.Approvers {
		m := PamWorkflowApproverModel{User: types.StringNull(), Team: types.StringNull()}
		switch {
		case a.Type == "team" || a.TeamUID != "":
			m.Team = types.StringValue(a.TeamUID)
		case a.Email != "":
			m.User = types.StringValue(a.Email)
		case a.UserID != nil:
			m.User = types.StringValue(fmt.Sprintf("user_id:%d", *a.UserID))
		}
		prev, known := existingApprovers[approverKey(m)]
		if known {
			// Keep the configured spelling of the email.
			if !prev.User.IsNull() {
				m.User = prev.User
			}
			m.Escalation = types.BoolValue(a.Escalation)
			if !a.Escalation && prev.Escalation.IsNull() {
				m.Escalation = types.BoolNull()
			}
			m.EscalationAfter = workflowDurationFromRead(a.EscalationAfter, prev.EscalationAfter)
		} else {
			m.Escalation = types.BoolValue(a.Escalation)
			m.EscalationAfter = workflowDurationFromRead(a.EscalationAfter, types.StringNull())
		}
		approval.Approvers = append(approval.Approvers, m)
	}
	// Keep request_approval when it is configured, or when Commander stores
	// anything non-default in it (so a change made elsewhere shows as drift).
	configured := existing != nil && existing.RequestApproval != nil
	nonDefault := p.ApprovalsNeeded > 0 || p.RequireReason || p.RequireTicket || len(approval.Approvers) > 0
	if configured || nonDefault {
		out.RequestApproval = approval
	}
	return out
}

// RefreshWorkflow re-reads the workflow of a resource whose state has one. It
// skips the extra command when state has none. On error it returns existing
// unchanged together with the error.
func RefreshWorkflow(ctx context.Context, apiManager *api.ApiManager, recordUID string, existing *PamWorkflowModel) (*PamWorkflowModel, error) {
	if existing == nil {
		return nil, nil
	}
	stored, err := readWorkflow(ctx, apiManager, recordUID)
	if err != nil {
		return existing, err
	}
	if stored == nil {
		return nil, nil
	}
	return workflowFromRead(stored, existing), nil
}

// ReadWorkflow reads the workflow for a data source. It returns (nil, nil)
// when the record has none.
func ReadWorkflow(ctx context.Context, apiManager *api.ApiManager, recordUID string) (*PamWorkflowModel, error) {
	stored, err := readWorkflow(ctx, apiManager, recordUID)
	if err != nil || stored == nil {
		return nil, err
	}
	return workflowFromRead(stored, nil), nil
}
