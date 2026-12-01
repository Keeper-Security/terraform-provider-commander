// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamrecords_test

import (
	"context"
	"strings"
	"testing"

	commonpamrecords "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/pam"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// keeperAiProtocol describes one connection protocol: its connection.protocol
// value, block name, the provider's real attribute schema for that block, and
// the recording settings KeeperAI needs on it.
type keeperAiProtocol struct {
	protocol  string
	block     string
	schema    map[string]schema.Attribute
	recording []string
}

var allRecording = []string{"session_recording", "typescript_recording", "recording_include_keys"}
var noTypescript = []string{"session_recording", "recording_include_keys"}

// Every protocol accepted by pam_machine/pam_directory (kubernetes, rdp, ssh,
// telnet, vnc) and pam_database (mysql, postgresql, sql-server, mariadb, oracle).
var keeperAiProtocols = []keeperAiProtocol{
	{commonpamrecords.ConnectionProtocolSsh, "ssh", commonpamrecords.ConnectionSshSchema(), allRecording},
	{commonpamrecords.ConnectionProtocolTelnet, "telnet", commonpamrecords.ConnectionTelnetSchema(), allRecording},
	{commonpamrecords.ConnectionProtocolKubernetes, "kubernetes", commonpamrecords.ConnectionKubernetesSchema(), allRecording},
	{commonpamrecords.ConnectionProtocolRdp, "rdp", commonpamrecords.ConnectionRdpSchema(), noTypescript},
	{commonpamrecords.ConnectionProtocolVnc, "vnc", commonpamrecords.ConnectionVncSchema(), noTypescript},
	{commonpamrecords.ConnectionProtocolMysql, "mysql", commonpamrecords.ConnectionDatabaseSchema(), allRecording},
	{commonpamrecords.ConnectionProtocolPostgreSql, "postgresql", commonpamrecords.ConnectionDatabaseSchema(), allRecording},
	{commonpamrecords.ConnectionProtocolSqlServer, "sql_server", commonpamrecords.ConnectionDatabaseSchema(), allRecording},
	{commonpamrecords.ConnectionProtocolMariaDb, "mariadb", commonpamrecords.ConnectionMariaDbOracleDatabaseSchema(), noTypescript},
	{commonpamrecords.ConnectionProtocolOracle, "oracle", commonpamrecords.ConnectionMariaDbOracleDatabaseSchema(), noTypescript},
}

func attrTypesOf(s map[string]schema.Attribute) map[string]attr.Type {
	out := make(map[string]attr.Type, len(s))
	for name, a := range s {
		out[name] = a.GetType()
	}
	return out
}

// protocolBlock builds the protocol block with the given recording settings
// (nil entries stay null) and every other attribute null.
func protocolBlock(t *testing.T, p keeperAiProtocol, values map[string]attr.Value) types.Object {
	t.Helper()
	attrTypes := attrTypesOf(p.schema)
	vals := make(map[string]attr.Value, len(attrTypes))
	for name, typ := range attrTypes {
		if v, ok := values[name]; ok {
			vals[name] = v
			continue
		}
		vals[name] = nullOf(t, typ)
	}
	obj, diags := types.ObjectValue(attrTypes, vals)
	if diags.HasError() {
		t.Fatalf("building %s block: %v", p.block, diags)
	}
	return obj
}

// nullOf returns the null value of any attribute type.
func nullOf(t *testing.T, typ attr.Type) attr.Value {
	t.Helper()
	ctx := context.Background()
	v, err := typ.ValueFromTerraform(ctx, tftypes.NewValue(typ.TerraformType(ctx), nil))
	if err != nil {
		t.Fatalf("null value for %T: %v", typ, err)
	}
	return v
}

func recordingValues(fields []string, value bool) map[string]attr.Value {
	out := map[string]attr.Value{}
	for _, f := range fields {
		out[f] = types.BoolValue(value)
	}
	return out
}

// pamSettingsObject builds the pam_settings object the validator sees.
// A nil block leaves the protocol block null.
func pamSettingsObject(t *testing.T, aiEnabled, connEnable attr.Value, p keeperAiProtocol, block *types.Object) types.Object {
	t.Helper()
	blockType := types.ObjectType{AttrTypes: attrTypesOf(p.schema)}
	blockValue := types.ObjectNull(blockType.AttrTypes)
	if block != nil {
		blockValue = *block
	}
	connTypes := map[string]attr.Type{"enable": types.BoolType, "protocol": types.StringType, p.block: blockType}
	conn, diags := types.ObjectValue(connTypes, map[string]attr.Value{
		"enable": connEnable, "protocol": types.StringValue(p.protocol), p.block: blockValue,
	})
	if diags.HasError() {
		t.Fatalf("building connection: %v", diags)
	}
	aiTypes := map[string]attr.Type{"enabled": types.BoolType}
	ai, diags := types.ObjectValue(aiTypes, map[string]attr.Value{"enabled": aiEnabled})
	if diags.HasError() {
		t.Fatalf("building keeper_ai: %v", diags)
	}
	obj, diags := types.ObjectValue(
		map[string]attr.Type{"connection": types.ObjectType{AttrTypes: connTypes}, "keeper_ai": types.ObjectType{AttrTypes: aiTypes}},
		map[string]attr.Value{"connection": conn, "keeper_ai": ai},
	)
	if diags.HasError() {
		t.Fatalf("building pam_settings: %v", diags)
	}
	return obj
}

func validateKeeperAi(obj types.Object) validator.ObjectResponse {
	var resp validator.ObjectResponse
	commonpamrecords.KeeperAiRequiresRecordingValidator().ValidateObject(context.Background(), validator.ObjectRequest{
		Path:        path.Root("pam_settings"),
		ConfigValue: obj,
	}, &resp)
	return resp
}

// The recording settings checked per protocol must be exactly the ones that
// protocol block has.
func TestKeeperAiRecordingFieldsMatchProtocolSchemas(t *testing.T) {
	for _, p := range keeperAiProtocols {
		var has []string
		for _, f := range allRecording {
			if _, ok := p.schema[f]; ok {
				has = append(has, f)
			}
		}
		if strings.Join(has, ",") != strings.Join(p.recording, ",") {
			t.Errorf("%s: schema has recording fields %v, test expects %v", p.block, has, p.recording)
		}
	}
}

func TestKeeperAiRequiresRecordingValidator_AllProtocols(t *testing.T) {
	for _, p := range keeperAiProtocols {
		on := types.BoolValue(true)

		allOn := protocolBlock(t, p, recordingValues(p.recording, true))
		if resp := validateKeeperAi(pamSettingsObject(t, on, on, p, &allOn)); resp.Diagnostics.HasError() {
			t.Errorf("%s: all recording settings true must be accepted, got %v", p.block, resp.Diagnostics)
		}

		// Each recording setting alone false or unset must be rejected and named.
		for _, missing := range p.recording {
			for _, bad := range []attr.Value{types.BoolValue(false), types.BoolNull()} {
				values := recordingValues(p.recording, true)
				values[missing] = bad
				block := protocolBlock(t, p, values)
				resp := validateKeeperAi(pamSettingsObject(t, on, on, p, &block))
				if !resp.Diagnostics.HasError() {
					t.Errorf("%s: %s = %v must be rejected", p.block, missing, bad)
					continue
				}
				if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, missing) || !strings.Contains(detail, "connection."+p.block) {
					t.Errorf("%s: error should name %s and connection.%s, got %q", p.block, missing, p.block, detail)
				}
			}
		}

		// A field the protocol does not have is never required.
		if len(p.recording) == 2 {
			if _, ok := p.schema["typescript_recording"]; ok {
				t.Errorf("%s: unexpected typescript_recording in schema", p.block)
			}
		}

		if resp := validateKeeperAi(pamSettingsObject(t, on, on, p, nil)); !resp.Diagnostics.HasError() {
			t.Errorf("%s: a missing protocol block must be rejected", p.block)
		}
		if resp := validateKeeperAi(pamSettingsObject(t, on, types.BoolValue(false), p, &allOn)); !resp.Diagnostics.HasError() {
			t.Errorf("%s: connection.enable = false must be rejected", p.block)
		}

		// enabled = false or unset is always allowed, even with recording off.
		allOff := protocolBlock(t, p, recordingValues(p.recording, false))
		for _, enabled := range []attr.Value{types.BoolValue(false), types.BoolNull()} {
			if resp := validateKeeperAi(pamSettingsObject(t, enabled, types.BoolValue(false), p, &allOff)); resp.Diagnostics.HasError() {
				t.Errorf("%s: keeper_ai.enabled = %v must be accepted, got %v", p.block, enabled, resp.Diagnostics)
			}
		}

		// Unknown values (e.g. from other resources) are left to apply time.
		values := recordingValues(p.recording, true)
		values[p.recording[0]] = types.BoolUnknown()
		unknown := protocolBlock(t, p, values)
		if resp := validateKeeperAi(pamSettingsObject(t, on, on, p, &unknown)); resp.Diagnostics.HasError() {
			t.Errorf("%s: an unknown recording setting must not be rejected, got %v", p.block, resp.Diagnostics)
		}
	}
}

func TestKeeperAiRequiresRecordingValidator_NoConnection(t *testing.T) {
	aiTypes := map[string]attr.Type{"enabled": types.BoolType}
	ai := types.ObjectValueMust(aiTypes, map[string]attr.Value{"enabled": types.BoolValue(true)})
	connTypes := map[string]attr.Type{"enable": types.BoolType, "protocol": types.StringType}
	obj := types.ObjectValueMust(
		map[string]attr.Type{"connection": types.ObjectType{AttrTypes: connTypes}, "keeper_ai": types.ObjectType{AttrTypes: aiTypes}},
		map[string]attr.Value{"connection": types.ObjectNull(connTypes), "keeper_ai": ai},
	)
	resp := validateKeeperAi(obj)
	if !resp.Diagnostics.HasError() {
		t.Fatal("keeper_ai.enabled = true without a connection block must be rejected")
	}
	if got := resp.Diagnostics.Errors()[0]; got.Summary() != "KeeperAI Requires Session Recording" {
		t.Errorf("unexpected summary %q", got.Summary())
	}
}
