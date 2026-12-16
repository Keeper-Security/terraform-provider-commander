// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamrecords_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/api"
	commonpamrecords "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/pam"
	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/utils"
	"github.com/Keeper-Security/terraform-provider-commander/tests/helpers"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type wf = commonpamrecords.PamWorkflowModel
type wfApprover = commonpamrecords.PamWorkflowApproverModel

func userApprover(email string) wfApprover {
	return wfApprover{User: types.StringValue(email), Team: types.StringNull(), Escalation: types.BoolNull(), EscalationAfter: types.StringNull()}
}

func teamEscalation(uid, after string) wfApprover {
	return wfApprover{User: types.StringNull(), Team: types.StringValue(uid), Escalation: types.BoolValue(true), EscalationAfter: types.StringValue(after)}
}

// baseWorkflow is a plan as Terraform would build it, defaults applied.
func baseWorkflow() *wf {
	return &wf{
		CheckoutNeeded:        types.BoolValue(true),
		StartAccessOnApproval: types.BoolValue(false),
		RequireMfa:            types.BoolValue(false),
		AccessDuration:        types.StringValue("90m"),
		AllowedDays:           tags("mon", "fri"),
		TimeRange:             types.StringValue("09:00-17:00"),
		Timezone:              types.StringUnknown(),
		RequestApproval: &commonpamrecords.PamWorkflowRequestApprovalModel{
			ApprovalsNeeded: types.Int32Value(1),
			RequireReason:   types.BoolValue(true),
			RequireTicket:   types.BoolValue(false),
			Approvers:       []wfApprover{userApprover("a@example.com"), teamEscalation("TeamUid123", "30m")},
		},
	}
}

// readResponse mirrors `pam workflow read --format json` through Service Mode
// (captured against Commander 18.1.11) for baseWorkflow().
func readResponse() map[string]interface{} {
	return map[string]interface{}{
		"record_uid": "rec-uid",
		"parameters": map[string]interface{}{
			"approvals_needed": 1, "checkout_needed": true, "start_access_on_approval": false,
			"require_reason": true, "require_ticket": false, "require_mfa": false,
			"access_duration": "1 hour",
			"allowed_times": map[string]interface{}{
				"allowed_days": []string{"Monday", "Friday"}, "time_ranges": []string{"09:00-17:00"}, "timezone": "Etc/UTC",
			},
		},
		"approvers": []map[string]interface{}{
			{"escalation": false, "type": "user", "email": "a@example.com"},
			{"escalation": true, "escalation_after": "30 minutes", "type": "team", "team_uid": "TeamUid123"},
		},
	}
}

// workflowServer answers reads with read (nil = no workflow) and records commands.
func workflowServer(t *testing.T, read func() map[string]interface{}) (*api.ApiManager, *[]string, func()) {
	t.Helper()
	return newJitApiManager(t, func(cmd string) interface{} {
		if strings.Contains(cmd, "pam workflow read") {
			if r := read(); r != nil {
				return r
			}
			return map[string]interface{}{"status": "no_workflow", "message": "No workflow configured"}
		}
		return map[string]interface{}{"status": "success"}
	})
}

func workflowCommands(commands []string) []string {
	var out []string
	for _, c := range commands {
		if strings.HasPrefix(c, utils.CmdPamWorkflow) && !strings.Contains(c, " read ") {
			out = append(out, c)
		}
	}
	return out
}

const wfFmt = " --format json"

func TestApplyWorkflow_CreateSequence(t *testing.T) {
	am, commands, closeFn := workflowServer(t, readResponse)
	defer closeFn()
	plan := baseWorkflow()
	if err := commonpamrecords.ApplyWorkflow(context.Background(), am, "rec-uid", plan, nil); err != nil {
		t.Fatalf("ApplyWorkflow failed: %v", err)
	}
	want := []string{
		`pam workflow create 'rec-uid' --approvals-needed 0 --checkout --require-reason --duration='90m' --allowed-days='mon,fri' --time-range='09:00-17:00'` + wfFmt,
		`pam workflow add-approver 'rec-uid' --team='TeamUid123' --escalation --escalation-after='30m'` + wfFmt,
		`pam workflow add-approver 'rec-uid' --user='a@example.com'` + wfFmt,
		`pam workflow update 'rec-uid' --approvals-needed 1` + wfFmt,
	}
	if got := workflowCommands(*commands); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("commands:\n got  %q\n want %q", got, want)
	}
	assertEqual(t, "timezone filled from read", plan.Timezone, types.StringValue("Etc/UTC"))
	assertEqual(t, "90m kept (reads back as 1 hour)", plan.AccessDuration, types.StringValue("90m"))
	for _, a := range plan.RequestApproval.Approvers {
		if !a.Team.IsNull() {
			assertEqual(t, "escalation_after kept", a.EscalationAfter, types.StringValue("30m"))
		}
	}
}

func TestApplyWorkflow_RollsBackWhenApproverFails(t *testing.T) {
	mock := &helpers.CommandServer{}
	var commands []string
	server := helpers.StartCommandServer500OnSubstring(mock, "add-approver", func(cmd string, _ int) (string, interface{}) {
		commands = append(commands, cmd)
		return "", map[string]interface{}{"status": "success"}
	})
	defer server.Close()
	am := &api.ApiManager{ServiceModeUrl: server.URL, ServiceModeApiKey: "k", HttpClient: server.Client(), RetryMaxAttempts: 1}

	err := commonpamrecords.ApplyWorkflow(context.Background(), am, "rec-uid", baseWorkflow(), nil)
	if err == nil {
		t.Fatal("expected an error when adding an approver fails")
	}
	if indexOfCommand(commands, "pam workflow delete 'rec-uid'") < 0 {
		t.Errorf("expected the partly created workflow to be deleted, got %v", commands)
	}
}

func TestApplyWorkflow_Updates(t *testing.T) {
	cases := []struct {
		name   string
		change func(p *wf)
		want   []string
	}{
		{"no change: no command", func(*wf) {}, nil},
		{"duration only", func(p *wf) { p.AccessDuration = types.StringValue("2h") }, []string{
			`pam workflow update 'rec-uid' --duration='2h'` + wfFmt,
		}},
		{"booleans", func(p *wf) { p.RequireMfa = types.BoolValue(true); p.CheckoutNeeded = types.BoolValue(false) }, []string{
			`pam workflow update 'rec-uid' --checkout false --require-mfa true` + wfFmt,
		}},
		{"days replaced", func(p *wf) { p.AllowedDays = tags("sat", "sun") }, []string{
			`pam workflow update 'rec-uid' --allowed-days='sat,sun'` + wfFmt,
		}},
		{"approver added and removed", func(p *wf) {
			p.RequestApproval.Approvers = []wfApprover{userApprover("b@example.com"), teamEscalation("TeamUid123", "30m")}
		}, []string{
			`pam workflow remove-approver 'rec-uid' --user='a@example.com'` + wfFmt,
			`pam workflow add-approver 'rec-uid' --user='b@example.com'` + wfFmt,
		}},
		{"escalation changed: remove then add", func(p *wf) { p.RequestApproval.Approvers[1] = teamEscalation("TeamUid123", "2h") }, []string{
			`pam workflow remove-approver 'rec-uid' --team='TeamUid123'` + wfFmt,
			`pam workflow add-approver 'rec-uid' --team='TeamUid123' --escalation --escalation-after='2h'` + wfFmt,
		}},
		{"email case only: no command", func(p *wf) { p.RequestApproval.Approvers[0] = userApprover("A@Example.com") }, nil},
	}
	for _, c := range cases {
		am, commands, closeFn := workflowServer(t, readResponse)
		state := baseWorkflow()
		state.Timezone = types.StringValue("Etc/UTC")
		plan := baseWorkflow()
		plan.Timezone = types.StringValue("Etc/UTC")
		c.change(plan)
		err := commonpamrecords.ApplyWorkflow(context.Background(), am, "rec-uid", plan, state)
		closeFn()
		if err != nil {
			t.Fatalf("%s: ApplyWorkflow failed: %v", c.name, err)
		}
		if got := workflowCommands(*commands); strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s:\n got  %q\n want %q", c.name, got, c.want)
		}
	}
}

// Commander cannot clear allowed days or the time range, so the workflow is
// deleted and created again, approvers included.
func TestApplyWorkflow_ClearingTimesRecreates(t *testing.T) {
	read := func() map[string]interface{} {
		r := readResponse()
		r["parameters"].(map[string]interface{})["allowed_times"] = nil
		return r
	}
	am, commands, closeFn := workflowServer(t, read)
	defer closeFn()
	state := baseWorkflow()
	plan := baseWorkflow()
	plan.AllowedDays = types.SetNull(types.StringType)
	plan.TimeRange = types.StringNull()
	if err := commonpamrecords.ApplyWorkflow(context.Background(), am, "rec-uid", plan, state); err != nil {
		t.Fatalf("ApplyWorkflow failed: %v", err)
	}
	got := workflowCommands(*commands)
	if len(got) < 2 || got[0] != `pam workflow delete 'rec-uid'`+wfFmt || !strings.HasPrefix(got[1], "pam workflow create 'rec-uid'") {
		t.Fatalf("expected delete then create, got %q", got)
	}
	if strings.Contains(got[1], "--allowed-days") || strings.Contains(got[1], "--time-range") {
		t.Errorf("recreate must not send the cleared times, got %q", got[1])
	}
	if indexOfCommand(got, "add-approver") < 0 {
		t.Errorf("approvers must be added again, got %q", got)
	}
}

func TestApplyWorkflow_Delete(t *testing.T) {
	am, commands, closeFn := workflowServer(t, func() map[string]interface{} { return nil })
	defer closeFn()
	if err := commonpamrecords.ApplyWorkflow(context.Background(), am, "rec-uid", nil, baseWorkflow()); err != nil {
		t.Fatalf("ApplyWorkflow failed: %v", err)
	}
	if got := workflowCommands(*commands); len(got) != 1 || got[0] != `pam workflow delete 'rec-uid'`+wfFmt {
		t.Errorf("expected one delete, got %q", got)
	}
}

// Commander reports a missing permission as a printed warning, not an error,
// so a workflow that is not there after apply must fail loudly.
func TestApplyWorkflow_NotStoredFails(t *testing.T) {
	am, _, closeFn := workflowServer(t, func() map[string]interface{} { return nil })
	defer closeFn()
	err := commonpamrecords.ApplyWorkflow(context.Background(), am, "rec-uid", baseWorkflow(), nil)
	if err == nil || !strings.Contains(err.Error(), "Can manage workflow settings") {
		t.Errorf("expected a permission hint, got %v", err)
	}
}

func TestRefreshWorkflow(t *testing.T) {
	am, commands, closeFn := workflowServer(t, readResponse)
	defer closeFn()

	got, err := commonpamrecords.RefreshWorkflow(context.Background(), am, "rec-uid", nil)
	if err != nil || got != nil || indexOfCommand(*commands, "pam workflow read") >= 0 {
		t.Errorf("no workflow in state: expected no command and nil, got %v %v %v", got, err, *commands)
	}

	existing := baseWorkflow()
	got, err = commonpamrecords.RefreshWorkflow(context.Background(), am, "rec-uid", existing)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertEqual(t, "access_duration kept", got.AccessDuration, types.StringValue("90m"))
	assertEqual(t, "allowed_days mapped to tokens", got.AllowedDays, tags("mon", "fri"))
	assertEqual(t, "timezone", got.Timezone, types.StringValue("Etc/UTC"))
	if got.RequestApproval == nil || len(got.RequestApproval.Approvers) != 2 {
		t.Fatalf("expected request_approval with 2 approvers, got %+v", got.RequestApproval)
	}
	assertEqual(t, "approvals_needed", got.RequestApproval.ApprovalsNeeded, types.Int32Value(1))
	assertEqual(t, "require_reason", got.RequestApproval.RequireReason, types.BoolValue(true))
	for _, a := range got.RequestApproval.Approvers {
		if !a.User.IsNull() {
			assertEqual(t, "user escalation stays null when false", a.Escalation, types.BoolNull())
		} else {
			assertEqual(t, "team escalation_after kept", a.EscalationAfter, types.StringValue("30m"))
		}
	}
}

func TestReadWorkflow_DataSource(t *testing.T) {
	am, _, closeFn := workflowServer(t, readResponse)
	defer closeFn()
	got, err := commonpamrecords.ReadWorkflow(context.Background(), am, "rec-uid")
	if err != nil || got == nil {
		t.Fatalf("expected a workflow, got %v %v", got, err)
	}
	assertEqual(t, "canonical duration", got.AccessDuration, types.StringValue("1h"))
	if got.RequestApproval == nil {
		t.Fatal("data source: request_approval should be reported when Commander stores approvals")
	}
	for _, a := range got.RequestApproval.Approvers {
		if !a.Team.IsNull() {
			assertEqual(t, "canonical escalation_after", a.EscalationAfter, types.StringValue("30m"))
			assertEqual(t, "escalation reported", a.Escalation, types.BoolValue(true))
		}
	}

	am2, _, closeFn2 := workflowServer(t, func() map[string]interface{} { return nil })
	defer closeFn2()
	if got, err := commonpamrecords.ReadWorkflow(context.Background(), am2, "rec-uid"); err != nil || got != nil {
		t.Errorf("no workflow: expected (nil, nil), got (%v, %v)", got, err)
	}
}

func TestWorkflowValidators(t *testing.T) {
	str := func(v validator.String, value string) bool {
		var resp validator.StringResponse
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("x"), ConfigValue: types.StringValue(value)}, &resp)
		return !resp.Diagnostics.HasError()
	}
	for value, ok := range map[string]bool{"30m": true, "2h": true, "1d": true, "0h": false, "90": false, "1w": false, "1h30m": false, "": false} {
		if got := str(commonpamrecords.WorkflowDurationValidator("access_duration"), value); got != ok {
			t.Errorf("duration %q: valid = %v, want %v", value, got, ok)
		}
	}
	// access_duration: at most two digits before the unit. Values that are not
	// durations at all are left to WorkflowDurationValidator.
	for value, ok := range map[string]bool{"9m": true, "30m": true, "99h": true, "99d": true, "100m": false, "120h": false, "365d": false, "1000d": false, "abc": true} {
		if got := str(commonpamrecords.WorkflowMaxDigitsValidator("access_duration", 2), value); got != ok {
			t.Errorf("access_duration digits %q: valid = %v, want %v", value, got, ok)
		}
	}
	for value, ok := range map[string]bool{"09:00-17:00": true, "00:00-23:59": true, "9:00-17:00": false, "24:00-25:00": false, "09:00": false} {
		if got := str(commonpamrecords.WorkflowTimeRangeValidator(), value); got != ok {
			t.Errorf("time range %q: valid = %v, want %v", value, got, ok)
		}
	}

	var setResp validator.SetResponse
	commonpamrecords.WorkflowDaysValidator().ValidateSet(context.Background(), validator.SetRequest{Path: path.Root("d"), ConfigValue: tags("mon", "Monday")}, &setResp)
	if !setResp.Diagnostics.HasError() {
		t.Error("allowed_days must reject full day names")
	}

	approverTypes := map[string]attr.Type{"user": types.StringType, "team": types.StringType, "escalation": types.BoolType, "escalation_after": types.StringType}
	approver := func(user, team attr.Value, escalation attr.Value, after attr.Value) bool {
		obj := types.ObjectValueMust(approverTypes, map[string]attr.Value{"user": user, "team": team, "escalation": escalation, "escalation_after": after})
		var resp validator.ObjectResponse
		commonpamrecords.WorkflowApproverValidator().ValidateObject(context.Background(), validator.ObjectRequest{Path: path.Root("a"), ConfigValue: obj}, &resp)
		return !resp.Diagnostics.HasError()
	}
	n, s, b := types.StringNull(), types.StringValue, types.BoolValue
	cases := []struct {
		name  string
		valid bool
		got   bool
	}{
		{"user only", true, approver(s("a@x.com"), n, types.BoolNull(), n)},
		{"team UID", true, approver(n, s("wz0sLbKVn6mr972cj53Sbw"), types.BoolNull(), n)},
		{"team name instead of UID", false, approver(n, s("terraform team"), b(true), s("30m"))},
		{"both", false, approver(s("a@x.com"), s("wz0sLbKVn6mr972cj53Sbw"), types.BoolNull(), n)},
		{"neither", false, approver(n, n, types.BoolNull(), n)},
		{"escalation_after without escalation", false, approver(s("a@x.com"), n, types.BoolNull(), s("30m"))},
		{"escalation_after with escalation", true, approver(s("a@x.com"), n, b(true), s("30m"))},
	}
	for _, c := range cases {
		if c.got != c.valid {
			t.Errorf("approver %s: valid = %v, want %v", c.name, c.got, c.valid)
		}
	}

	wfTypes := map[string]attr.Type{"approvals_needed": types.Int32Type, "approvers": types.SetType{ElemType: types.ObjectType{AttrTypes: approverTypes}}}
	required := func(needed int32, approvers types.Set) bool {
		obj := types.ObjectValueMust(wfTypes, map[string]attr.Value{"approvals_needed": types.Int32Value(needed), "approvers": approvers})
		var resp validator.ObjectResponse
		commonpamrecords.WorkflowApproversRequiredValidator().ValidateObject(context.Background(), validator.ObjectRequest{Path: path.Root("w"), ConfigValue: obj}, &resp)
		return !resp.Diagnostics.HasError()
	}
	one := types.SetValueMust(types.ObjectType{AttrTypes: approverTypes}, []attr.Value{types.ObjectValueMust(approverTypes,
		map[string]attr.Value{"user": s("a@x.com"), "team": n, "escalation": types.BoolNull(), "escalation_after": n})})
	none := types.SetNull(types.ObjectType{AttrTypes: approverTypes})
	if !required(0, none) || required(1, none) || !required(1, one) {
		t.Error("approvals_needed > 0 must require an approver, and 0 must not")
	}
	missing := types.ObjectValueMust(wfTypes, map[string]attr.Value{"approvals_needed": types.Int32Null(), "approvers": none})
	var resp validator.ObjectResponse
	commonpamrecords.WorkflowApproversRequiredValidator().ValidateObject(context.Background(), validator.ObjectRequest{Path: path.Root("w"), ConfigValue: missing}, &resp)
	if !resp.Diagnostics.HasError() {
		t.Error("approvals_needed must be required when the workflow is configured")
	}
}

// 60m and 1h are the same duration, so changing the spelling sends nothing.
func TestApplyWorkflow_EquivalentDurationSendsNothing(t *testing.T) {
	am, commands, closeFn := workflowServer(t, readResponse)
	defer closeFn()
	state, plan := baseWorkflow(), baseWorkflow()
	state.AccessDuration, plan.AccessDuration = types.StringValue("1h"), types.StringValue("60m")
	state.Timezone, plan.Timezone = types.StringValue("Etc/UTC"), types.StringValue("Etc/UTC")
	if err := commonpamrecords.ApplyWorkflow(context.Background(), am, "rec-uid", plan, state); err != nil {
		t.Fatalf("ApplyWorkflow failed: %v", err)
	}
	if got := workflowCommands(*commands); len(got) != 0 {
		t.Errorf("expected no commands, got %q", got)
	}
}

// Without request_approval there are no approvals, reason, ticket or
// approvers: no approver/approval commands, and a default read-back keeps
// request_approval absent so the plan stays clean.
func TestApplyWorkflow_WithoutRequestApproval(t *testing.T) {
	read := func() map[string]interface{} {
		r := readResponse()
		params := r["parameters"].(map[string]interface{})
		params["approvals_needed"], params["require_reason"] = 0, false
		r["approvers"] = []map[string]interface{}{}
		return r
	}
	am, commands, closeFn := workflowServer(t, read)
	defer closeFn()
	plan := baseWorkflow()
	plan.RequestApproval = nil
	if err := commonpamrecords.ApplyWorkflow(context.Background(), am, "rec-uid", plan, nil); err != nil {
		t.Fatalf("ApplyWorkflow failed: %v", err)
	}
	want := []string{
		`pam workflow create 'rec-uid' --approvals-needed 0 --checkout --duration='90m' --allowed-days='mon,fri' --time-range='09:00-17:00'` + wfFmt,
	}
	if got := workflowCommands(*commands); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("commands:\n got  %q\n want %q", got, want)
	}
	if plan.RequestApproval != nil {
		t.Errorf("request_approval must stay absent after a default read-back, got %+v", plan.RequestApproval)
	}

	// Removing request_approval from an existing workflow resets the approval
	// settings and removes the approvers.
	am2, commands2, closeFn2 := workflowServer(t, read)
	defer closeFn2()
	state := baseWorkflow()
	state.Timezone = types.StringValue("Etc/UTC")
	plan2 := baseWorkflow()
	plan2.Timezone = types.StringValue("Etc/UTC")
	plan2.RequestApproval = nil
	if err := commonpamrecords.ApplyWorkflow(context.Background(), am2, "rec-uid", plan2, state); err != nil {
		t.Fatalf("ApplyWorkflow failed: %v", err)
	}
	got := strings.Join(workflowCommands(*commands2), "\n")
	for _, want := range []string{"remove-approver 'rec-uid' --team='TeamUid123'", "remove-approver 'rec-uid' --user='a@example.com'", "--approvals-needed 0", "--require-reason false"} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in commands, got %q", want, got)
		}
	}
}
