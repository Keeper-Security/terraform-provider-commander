// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamrecords_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/api"
	commonpamrecords "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/pam"
	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/utils"
	"github.com/Keeper-Security/terraform-provider-commander/tests/helpers"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func jit(v types.Bool) *commonpamrecords.CommonPamSettingsJitResourceModel {
	return &commonpamrecords.CommonPamSettingsJitResourceModel{CreateEphemeral: v}
}

// fullJit sets every JIT attribute, using a domain ephemeral account.
func fullJit() *commonpamrecords.CommonPamSettingsJitResourceModel {
	return &commonpamrecords.CommonPamSettingsJitResourceModel{
		CreateEphemeral:       types.BoolValue(true),
		Elevate:               types.BoolValue(true),
		ElevationMethod:       types.StringValue("group"),
		ElevationString:       types.StringValue("cn=admins:ops"),
		BaseDistinguishedName: types.StringValue("OU=Users,DC=corp,DC=example"),
		EphemeralAccountType:  types.StringValue("domain"),
		PamDirectoryRecord:    types.StringValue("dirUID123"),
	}
}

// newJitApiManager starts a mock Service Mode. respond returns the response
// data for a command; the mock does not JSON-escape message, so multi-line
// output is returned as data lines.
func newJitApiManager(t *testing.T, respond func(cmd string) interface{}) (*api.ApiManager, *[]string, func()) {
	t.Helper()
	var commands []string
	mock := &helpers.CommandServer{}
	server := helpers.StartCommandServer(mock, func(cmd string, _ int) (string, interface{}) {
		commands = append(commands, cmd)
		if respond != nil {
			return "", respond(cmd)
		}
		return "", nil
	})
	am := &api.ApiManager{ServiceModeUrl: server.URL, ServiceModeApiKey: "test-key", HttpClient: server.Client()}
	return am, &commands, server.Close
}

func indexOfCommand(commands []string, substr string) int {
	for i, c := range commands {
		if strings.Contains(c, substr) {
			return i
		}
	}
	return -1
}

func TestParseJitShowOutput(t *testing.T) {
	cases := []struct {
		name   string
		output string
		want   *bool
	}{
		{"true", "JIT Settings for JIT Test Machine (ptubzLtRoMdCk5hEMChKXg):\n  Create Ephemeral: True\n", boolPtr(true)},
		{"false", "JIT Settings for X (uid):\n  Create Ephemeral: False", boolPtr(false)},
		{"array message with ANSI colours", `["\u001b[94mJIT Settings for X\u001b[0m (uid):","  Create Ephemeral: True"]`, boolPtr(true)},
		{"not configured", "JIT Settings for X (uid):\n  No JIT settings configured.\n", nil},
		{"empty", "", nil},
	}
	for _, c := range cases {
		got := commonpamrecords.ParseJitShowOutput(c.output)
		switch {
		case c.want == nil && got != nil:
			t.Errorf("%s: expected nil, got %v", c.name, got.CreateEphemeral)
		case c.want != nil && got == nil:
			t.Errorf("%s: expected %v, got nil", c.name, *c.want)
		case c.want != nil && got.CreateEphemeral.ValueBool() != *c.want:
			t.Errorf("%s: expected %v, got %v", c.name, *c.want, got.CreateEphemeral)
		}
	}
}

// Service Mode returns multi-line output as a JSON array of trimmed lines
// (KeeperResponseParser._format_multiline_message), kept as JSON text by
// FlexibleMessage.
func TestParseJitShowOutput_AllFieldsServiceModeArray(t *testing.T) {
	output := `["JIT Settings for JIT Test Machine (ptubzLtRoMdCk5hEMChKXg):","Create Ephemeral: True","Elevate: False",` +
		`"Elevation Method: role","Elevation String: cn=admins:ops","Base Distinguished Name: OU=Users,DC=corp,DC=example",` +
		`"Ephemeral Account Type: domain","PAM Directory: Corp AD (dirUID123)"]`
	got := commonpamrecords.ParseJitShowOutput(output)
	if got == nil {
		t.Fatal("expected settings, got nil")
	}
	checks := []struct {
		name string
		got  attr.Value
		want attr.Value
	}{
		{"create_ephemeral", got.CreateEphemeral, types.BoolValue(true)},
		{"elevate", got.Elevate, types.BoolValue(false)},
		{"elevation_method", got.ElevationMethod, types.StringValue("role")},
		{"elevation_string keeps colons in the value", got.ElevationString, types.StringValue("cn=admins:ops")},
		{"base_distinguished_name", got.BaseDistinguishedName, types.StringValue("OU=Users,DC=corp,DC=example")},
		{"ephemeral_account_type", got.EphemeralAccountType, types.StringValue("domain")},
		{"pam_directory_record is the UID in parentheses", got.PamDirectoryRecord, types.StringValue("dirUID123")},
	}
	for _, c := range checks {
		if !c.got.Equal(c.want) {
			t.Errorf("%s: got %v, want %v", c.name, c.got, c.want)
		}
	}
}

// Fields Commander does not print must read back as null, not as zero values.
func TestParseJitShowOutput_UnsetFieldsAreNull(t *testing.T) {
	got := commonpamrecords.ParseJitShowOutput(`["JIT Settings for X (uid):","Elevate: True"]`)
	if got == nil {
		t.Fatal("expected settings, got nil")
	}
	if !got.Elevate.ValueBool() {
		t.Errorf("elevate: got %v, want true", got.Elevate)
	}
	for name, v := range map[string]attr.Value{
		"create_ephemeral": got.CreateEphemeral, "elevation_method": got.ElevationMethod,
		"ephemeral_account_type": got.EphemeralAccountType, "pam_directory_record": got.PamDirectoryRecord,
	} {
		if !v.IsNull() {
			t.Errorf("%s: expected null, got %v", name, v)
		}
	}
}

func TestBuildPamJitCommands(t *testing.T) {
	cases := []struct {
		name        string
		plan, state *commonpamrecords.CommonPamSettingsJitResourceModel
		want        []string
	}{
		{
			name: "every flag",
			plan: fullJit(),
			want: []string{`pam connection jit 'rec-uid' --configuration='config-uid' --create-ephemeral true --elevate true` +
				` --elevation-method='group' --elevation-string='cn=admins:ops' --base-distinguished-name='OU=Users,DC=corp,DC=example'` +
				` --ephemeral-account-type='domain' --pam-directory-record='dirUID123'`},
		},
		{
			name:  "changed value only: single set",
			plan:  jit(types.BoolValue(false)),
			state: jit(types.BoolValue(true)),
			want:  []string{`pam connection jit 'rec-uid' --configuration='config-uid' --create-ephemeral false`},
		},
		{
			name:  "cleared value: remove then set",
			plan:  &commonpamrecords.CommonPamSettingsJitResourceModel{CreateEphemeral: types.BoolValue(true)},
			state: &commonpamrecords.CommonPamSettingsJitResourceModel{CreateEphemeral: types.BoolValue(true), Elevate: types.BoolValue(true)},
			want: []string{
				`pam connection jit 'rec-uid' --configuration='config-uid' --remove`,
				`pam connection jit 'rec-uid' --configuration='config-uid' --create-ephemeral true`,
			},
		},
		{
			name:  "block removed: remove only",
			plan:  nil,
			state: fullJit(),
			want:  []string{`pam connection jit 'rec-uid' --configuration='config-uid' --remove`},
		},
	}
	for _, c := range cases {
		am, commands, closeFn := newJitApiManager(t, nil)
		state := sshPamSettings(c.state)
		if c.state == nil {
			state = nil
		}
		err := commonpamrecords.ApplyPamSettings(context.Background(), am, utils.CmdRecordUpdate, "rec-uid", sshPamSettings(c.plan), state)
		closeFn()
		if err != nil {
			t.Fatalf("%s: ApplyPamSettings failed: %v", c.name, err)
		}
		var got []string
		for _, cmd := range *commands {
			if strings.HasPrefix(cmd, utils.CmdPamConnectionJit) {
				got = append(got, cmd)
			}
		}
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s:\n got  %q\n want %q", c.name, got, c.want)
		}
	}
}

func jitObject(t *testing.T, accountType, directory attr.Value) types.Object {
	t.Helper()
	attrTypes := map[string]attr.Type{"ephemeral_account_type": types.StringType, "pam_directory_record": types.StringType}
	obj, diags := types.ObjectValue(attrTypes, map[string]attr.Value{"ephemeral_account_type": accountType, "pam_directory_record": directory})
	if diags.HasError() {
		t.Fatalf("building object: %v", diags)
	}
	return obj
}

func TestJitDomainDirectoryValidator(t *testing.T) {
	cases := []struct {
		name             string
		accountType, dir attr.Value
		wantErr          bool
	}{
		{"domain with directory", types.StringValue("domain"), types.StringValue("dirUID123"), false},
		{"domain without directory", types.StringValue("domain"), types.StringNull(), true},
		{"directory without domain", types.StringValue("linux"), types.StringValue("dirUID123"), true},
		{"directory with no account type", types.StringNull(), types.StringValue("dirUID123"), true},
		{"neither", types.StringNull(), types.StringNull(), false},
		{"linux without directory", types.StringValue("linux"), types.StringNull(), false},
		{"unknown account type", types.StringUnknown(), types.StringNull(), false},
	}
	for _, c := range cases {
		var resp validator.ObjectResponse
		commonpamrecords.JitDomainDirectoryValidator().ValidateObject(context.Background(), validator.ObjectRequest{
			Path:        path.Root("pam_settings").AtName("jit"),
			ConfigValue: jitObject(t, c.accountType, c.dir),
		}, &resp)
		if resp.Diagnostics.HasError() != c.wantErr {
			t.Errorf("%s: error = %v, want %v (%v)", c.name, resp.Diagnostics.HasError(), c.wantErr, resp.Diagnostics)
		}
	}
}

func TestJitSettingsNeedApply(t *testing.T) {
	on, off, null := types.BoolValue(true), types.BoolValue(false), types.BoolNull()
	cases := []struct {
		name        string
		plan, state *commonpamrecords.CommonPamSettingsJitResourceModel
		want        bool
	}{
		{"both absent", nil, nil, false},
		{"all-null block equals absent", jit(null), nil, false},
		{"first apply", jit(on), nil, true},
		{"unchanged", jit(on), jit(on), false},
		{"changed", jit(off), jit(on), true},
		{"block removed", nil, jit(on), true},
		{"block emptied", jit(null), jit(off), true},
		{"string field changed", &commonpamrecords.CommonPamSettingsJitResourceModel{ElevationMethod: types.StringValue("role")},
			&commonpamrecords.CommonPamSettingsJitResourceModel{ElevationMethod: types.StringValue("group")}, true},
		{"string-only block unchanged", &commonpamrecords.CommonPamSettingsJitResourceModel{ElevationString: types.StringValue("sudo")},
			&commonpamrecords.CommonPamSettingsJitResourceModel{ElevationString: types.StringValue("sudo")}, false},
	}
	for _, c := range cases {
		if got := commonpamrecords.JitSettingsNeedApply(c.plan, c.state); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func sshPamSettings(jitBlock *commonpamrecords.CommonPamSettingsJitResourceModel) *commonpamrecords.CommonPamSettingsFieldResourceModel {
	conn := &commonpamrecords.CommonPamSettingsConnectionResourceModel{}
	conn.Enable = types.BoolValue(true)
	conn.Protocol = types.StringValue(commonpamrecords.ConnectionProtocolSsh)
	conn.ConnectionPort = types.Int32Value(22)
	conn.Ssh = &commonpamrecords.ConnectionSshModel{}
	s := &commonpamrecords.CommonPamSettingsFieldResourceModel{Connection: conn}
	s.Configuration = types.StringValue("config-uid")
	s.Jit = jitBlock
	return s
}

// On create the record has no configuration link yet and `pam connection jit`
// requires one, so the link must come first; JIT must then be written before
// the connection edit so the main DAG entry ends up newest again.
func TestApplyPamSettings_Jit_CreateOrdersLinkJitThenConnection(t *testing.T) {
	am, commands, closeFn := newJitApiManager(t, nil)
	defer closeFn()

	plan := sshPamSettings(jit(types.BoolValue(true)))
	if err := commonpamrecords.ApplyPamSettings(context.Background(), am, utils.CmdRecordUpdate, "rec-uid", plan, nil); err != nil {
		t.Fatalf("ApplyPamSettings failed: %v", err)
	}

	jitIdx := indexOfCommand(*commands, utils.CmdPamConnectionJit)
	if jitIdx < 0 {
		t.Fatalf("expected a pam connection jit command, got %v", *commands)
	}
	if want := `pam connection jit 'rec-uid' --configuration='config-uid' --create-ephemeral true`; (*commands)[jitIdx] != want {
		t.Errorf("jit command = %q, want %q", (*commands)[jitIdx], want)
	}
	linkIdx := indexOfCommand(*commands, utils.CmdPamConnectionEdit)
	if linkIdx < 0 || linkIdx > jitIdx {
		t.Errorf("expected the configuration link (pam connection edit) before the jit command, got %v", *commands)
	}
	if strings.Contains((*commands)[linkIdx], utils.FlagConnections) {
		t.Errorf("first pam connection edit should only link the configuration, got %q", (*commands)[linkIdx])
	}
	lastEdit := -1
	for i, c := range *commands {
		if strings.Contains(c, utils.CmdPamConnectionEdit) && strings.Contains(c, utils.FlagConnections) {
			lastEdit = i
		}
	}
	if lastEdit < jitIdx {
		t.Errorf("expected the connection edit after the jit command, got %v", *commands)
	}
}

func TestApplyPamSettings_Jit_AlreadyLinkedSkipsExtraLink(t *testing.T) {
	am, commands, closeFn := newJitApiManager(t, nil)
	defer closeFn()

	state := sshPamSettings(jit(types.BoolValue(false)))
	plan := sshPamSettings(jit(types.BoolValue(true)))
	if err := commonpamrecords.ApplyPamSettings(context.Background(), am, utils.CmdRecordUpdate, "rec-uid", plan, state); err != nil {
		t.Fatalf("ApplyPamSettings failed: %v", err)
	}
	jitIdx := indexOfCommand(*commands, utils.CmdPamConnectionJit)
	if jitIdx < 0 {
		t.Fatalf("expected a pam connection jit command, got %v", *commands)
	}
	for _, c := range (*commands)[:jitIdx] {
		if strings.Contains(c, utils.CmdPamConnectionEdit) {
			t.Errorf("did not expect a pam connection edit before jit when already linked, got %v", *commands)
		}
	}
}

func TestApplyPamSettings_Jit_UnchangedSendsNoJitCommand(t *testing.T) {
	am, commands, closeFn := newJitApiManager(t, nil)
	defer closeFn()

	plan := sshPamSettings(jit(types.BoolValue(true)))
	state := sshPamSettings(jit(types.BoolValue(true)))
	if err := commonpamrecords.ApplyPamSettings(context.Background(), am, utils.CmdRecordUpdate, "rec-uid", plan, state); err != nil {
		t.Fatalf("ApplyPamSettings failed: %v", err)
	}
	if indexOfCommand(*commands, utils.CmdPamConnectionJit) >= 0 {
		t.Errorf("did not expect a jit command when JIT is unchanged, got %v", *commands)
	}
}

func TestApplyPamSettings_Jit_RemovedSendsRemove(t *testing.T) {
	am, commands, closeFn := newJitApiManager(t, nil)
	defer closeFn()

	state := sshPamSettings(jit(types.BoolValue(true)))
	plan := sshPamSettings(nil)
	if err := commonpamrecords.ApplyPamSettings(context.Background(), am, utils.CmdRecordUpdate, "rec-uid", plan, state); err != nil {
		t.Fatalf("ApplyPamSettings failed: %v", err)
	}
	idx := indexOfCommand(*commands, utils.CmdPamConnectionJit)
	if idx < 0 {
		t.Fatalf("expected a jit --remove command, got %v", *commands)
	}
	if want := `pam connection jit 'rec-uid' --configuration='config-uid' --remove`; (*commands)[idx] != want {
		t.Errorf("jit command = %q, want %q", (*commands)[idx], want)
	}
}

// brokenDagRecord mirrors `get --format json --include-dag` right after a
// `pam connection jit` write (captured against Commander 18.1.11): Commander
// cannot decode the newest DAG entry, so pamSettingsEnabled is all null and
// vertex_content is absent, while the configuration link edge is intact.
func brokenDagRecord() *utils.VaultRecordGetResponse {
	return &utils.VaultRecordGetResponse{
		Fields: []utils.VaultRecordFieldResponse{{
			Type:  "pamSettings",
			Value: json.RawMessage(`[{"allowSupplyHost":false,"portForward":{"port":"22"},"connection":{"protocol":"ssh","port":"22"}}]`),
		}},
		PamSettingsEnabled: &utils.PamSettingsEnabledResponse{},
		DagDebug: &utils.DagDebugResponse{
			ContentError: "Cannot decode JSON. Is the content a dictionary? : 'utf-8' codec can't decode byte 0xfc in position 0: invalid start byte",
			AllEdges: []utils.DagDebugEdgeResponse{
				{Type: "link", HeadUID: "dTYuQcFsDO7u5q4dq7oYsQ"},
				{Type: "data", HeadUID: "ptubzLtRoMdCk5hEMChKXg"},
			},
		},
	}
}

func priorSshState() *commonpamrecords.CommonPamSettingsFieldResourceModel {
	s := sshPamSettings(jit(types.BoolValue(true)))
	s.Configuration = types.StringValue("dTYuQcFsDO7u5q4dq7oYsQ")
	s.Connection.Ssh.SessionRecording = types.BoolValue(true)
	s.Connection.Ssh.TypescriptRecording = types.BoolValue(true)
	s.Connection.Ssh.RotateOnTermination = types.BoolValue(true)
	s.Tunnel = &commonpamrecords.CommonPamSettingsTunnelResourceModel{
		Enable:           types.BoolValue(true),
		RemoteTargetPort: types.Int32Value(22),
	}
	return s
}

func TestExtractPamSettingsFromResponse_UnreadableDagKeepsEnabledFlagsFromState(t *testing.T) {
	got := commonpamrecords.ExtractPamSettingsFromResponse(brokenDagRecord(), priorSshState())

	if !got.Connection.Enable.ValueBool() {
		t.Error("connection.enable should keep the prior true value")
	}
	if got.Tunnel == nil || !got.Tunnel.Enable.ValueBool() {
		t.Errorf("tunnel.enable should keep the prior true value, got %+v", got.Tunnel)
	}
	ssh := got.Connection.Ssh
	if !ssh.SessionRecording.ValueBool() || !ssh.TypescriptRecording.ValueBool() || !ssh.RotateOnTermination.ValueBool() {
		t.Errorf("ssh recording/rotate flags should keep prior values, got session=%v typescript=%v rotate=%v",
			ssh.SessionRecording, ssh.TypescriptRecording, ssh.RotateOnTermination)
	}
	if got.Configuration.ValueString() != "dTYuQcFsDO7u5q4dq7oYsQ" {
		t.Errorf("configuration should still be read from the link edge, got %v", got.Configuration)
	}
	if got.Tunnel.RemoteTargetPort.ValueInt32() != 22 {
		t.Errorf("tunnel port should still be read from the pamSettings field, got %v", got.Tunnel.RemoteTargetPort)
	}
	if got.Jit == nil || !got.Jit.CreateEphemeral.ValueBool() {
		t.Errorf("jit should be preserved from state for the separate --show read, got %+v", got.Jit)
	}
}

// Without content_error the fallback must not apply: null pamSettingsEnabled
// values are read as they are, so real changes still show as drift.
func TestExtractPamSettingsFromResponse_ReadableDagDoesNotUseFallback(t *testing.T) {
	rec := brokenDagRecord()
	rec.DagDebug.ContentError = ""
	rec.PamSettingsEnabled = &utils.PamSettingsEnabledResponse{Tunneling: boolPtr(false)}

	got := commonpamrecords.ExtractPamSettingsFromResponse(rec, priorSshState())
	if got.Tunnel == nil || got.Tunnel.Enable.ValueBool() {
		t.Errorf("tunnel.enable should come from the API (false), got %+v", got.Tunnel)
	}
}

func TestRefreshJitSettings(t *testing.T) {
	cases := []struct {
		name     string
		output   []string
		existing *commonpamrecords.CommonPamSettingsJitResourceModel
		wantCmd  bool
		want     types.Bool
	}{
		{"reads true", []string{"JIT Settings for X (uid):", "Create Ephemeral: True"}, jit(types.BoolValue(false)), true, types.BoolValue(true)},
		{"vault has none: null for drift", []string{"JIT Settings for X (uid):", "No JIT settings configured."}, jit(types.BoolValue(true)), true, types.BoolNull()},
		{"no jit in state: no command", nil, nil, false, types.BoolNull()},
	}
	for _, c := range cases {
		am, commands, closeFn := newJitApiManager(t, func(string) interface{} { return c.output })
		got, err := commonpamrecords.RefreshJitSettings(context.Background(), am, "rec-uid", types.StringValue("config-uid"), c.existing)
		closeFn()
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", c.name, err)
		}
		ran := indexOfCommand(*commands, utils.CmdPamConnectionJit) >= 0
		if ran != c.wantCmd {
			t.Errorf("%s: command run = %v, want %v (%v)", c.name, ran, c.wantCmd, *commands)
		}
		if !c.wantCmd {
			if got != c.existing {
				t.Errorf("%s: expected existing to be returned unchanged", c.name)
			}
			continue
		}
		if want := `pam connection jit 'rec-uid' --configuration='config-uid' --show`; (*commands)[indexOfCommand(*commands, utils.CmdPamConnectionJit)] != want {
			t.Errorf("%s: show command = %q, want %q", c.name, (*commands)[indexOfCommand(*commands, utils.CmdPamConnectionJit)], want)
		}
		if got == nil || !got.CreateEphemeral.Equal(c.want) {
			t.Errorf("%s: got %+v, want create_ephemeral=%v", c.name, got, c.want)
		}
	}
}

func TestJitBaseDistinguishedNameValidator(t *testing.T) {
	cases := []struct {
		name        string
		accountType attr.Value
		baseDN      attr.Value
		wantErr     bool
	}{
		{"domain with base DN", types.StringValue("domain"), types.StringValue("OU=Users,DC=corp"), false},
		{"linux with base DN", types.StringValue("linux"), types.StringValue("OU=Users,DC=corp"), true},
		{"windows with base DN", types.StringValue("windows"), types.StringValue("OU=Users,DC=corp"), true},
		{"no account type with base DN", types.StringNull(), types.StringValue("OU=Users,DC=corp"), true},
		{"linux without base DN", types.StringValue("linux"), types.StringNull(), false},
		{"domain without base DN", types.StringValue("domain"), types.StringNull(), false},
		{"unknown account type", types.StringUnknown(), types.StringValue("OU=Users,DC=corp"), false},
		{"unknown base DN", types.StringValue("linux"), types.StringUnknown(), false},
	}
	attrTypes := map[string]attr.Type{"ephemeral_account_type": types.StringType, "base_distinguished_name": types.StringType}
	for _, c := range cases {
		obj, diags := types.ObjectValue(attrTypes, map[string]attr.Value{"ephemeral_account_type": c.accountType, "base_distinguished_name": c.baseDN})
		if diags.HasError() {
			t.Fatalf("%s: building object: %v", c.name, diags)
		}
		var resp validator.ObjectResponse
		commonpamrecords.JitBaseDistinguishedNameValidator().ValidateObject(context.Background(), validator.ObjectRequest{
			Path:        path.Root("pam_settings").AtName("jit"),
			ConfigValue: obj,
		}, &resp)
		if resp.Diagnostics.HasError() != c.wantErr {
			t.Errorf("%s: error = %v, want %v (%v)", c.name, resp.Diagnostics.HasError(), c.wantErr, resp.Diagnostics)
		}
	}
}
