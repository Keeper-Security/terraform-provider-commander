// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamrecords

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/api"
	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ExtractFirstTextFieldValue finds a field with type "text" and the given label,
// then returns the first string from its value array. Returns "" if not found.
// Reusable across pamMachine, pamDatabase, pamDirectory, etc.
func ExtractFirstTextFieldValue(fields []utils.VaultRecordFieldResponse, label string) string {
	for i := range fields {
		f := &fields[i]
		if f.Type != "text" || f.Label != label {
			continue
		}
		var vals []string
		if err := json.Unmarshal(f.Value, &vals); err != nil {
			continue
		}
		if len(vals) > 0 {
			return strings.TrimSpace(vals[0])
		}
	}
	return ""
}

// ExtractPamSettingsFromResponse reads pamSettings from the API response and
// populates a CommonPamSettingsFieldResourceModel.
//   - allow_supply_host comes from fields[type=pamSettings].value[0].allowSupplyHost
//   - configuration comes from dagDebug.all_edges where type="link" → head_uid
//
// Fields not available from the API are preserved from existingState.
// Returns nil if no pamSettings field is found and existingState is nil.
func ExtractPamSettingsFromResponse(rec *utils.VaultRecordGetResponse, existingState *CommonPamSettingsFieldResourceModel) *CommonPamSettingsFieldResourceModel {
	var raw *utils.PamSettingsFieldValueResponse
	for i := range rec.Fields {
		f := &rec.Fields[i]
		if f.Type != "pamSettings" {
			continue
		}
		var vals []utils.PamSettingsFieldValueResponse
		if err := json.Unmarshal(f.Value, &vals); err != nil {
			break
		}
		if len(vals) > 0 {
			raw = &vals[0]
		}
		break
	}

	configuration := extractConfigurationFromDagDebug(rec.DagDebug)
	adminCredential := extractAdminCredential(rec.AssociatedCredentials)

	if raw == nil && configuration == "" && adminCredential == "" && existingState == nil {
		return nil
	}

	result := &CommonPamSettingsFieldResourceModel{}

	// Preserve state values for fields the API does not return.
	if existingState != nil {
		result.Connection = existingState.Connection
		result.Tunnel = existingState.Tunnel
		result.Configuration = existingState.Configuration
		result.AdministrativeCredentials = existingState.AdministrativeCredentials
		result.KeeperDB = existingState.KeeperDB
		result.Jit = existingState.Jit
		result.Ai = existingState.Ai
		result.Workflow = existingState.Workflow
	}

	if raw != nil {
		result.AllowSupplyHost = types.BoolValue(raw.AllowSupplyHost)
	} else if existingState != nil {
		result.AllowSupplyHost = existingState.AllowSupplyHost
	}

	if configuration != "" {
		result.Configuration = types.StringValue(configuration)
	}

	if adminCredential != "" {
		result.AdministrativeCredentials = types.StringValue(adminCredential)
	} else {
		result.AdministrativeCredentials = types.StringNull()
	}

	// When Commander cannot decode the DAG entry (e.g. after a JIT write),
	// pamSettingsEnabled is all null; read those values from prior state.
	pamEnabled, dagDebug := rec.PamSettingsEnabled, rec.DagDebug
	if dagContentUnreadable(rec) && existingState != nil {
		pamEnabled, dagDebug = fallbackDagState(existingState, rec.DagDebug)
	}

	result.Tunnel = extractTunnelFromResponse(raw, pamEnabled)
	result.Connection = extractConnectionFromResponse(raw, pamEnabled, rec.AssociatedCredentials, dagDebug, existingState)
	result.KeeperDB = extractKeeperDbFromConnection(raw)

	if !connectionHasMaterialConfig(result.Connection) {
		if existingState != nil && existingState.Connection != nil {
			result.Connection = existingState.Connection
		} else {
			result.Connection = nil
		}
	}

	if !tunnelHasMaterialConfig(result.Tunnel) {
		if existingState != nil && existingState.Tunnel != nil {
			result.Tunnel = existingState.Tunnel
		} else {
			result.Tunnel = nil
		}
	}

	if !keeperDbHasMaterialConfig(result.KeeperDB) {
		if existingState != nil && existingState.KeeperDB != nil {
			result.KeeperDB = existingState.KeeperDB
		} else {
			result.KeeperDB = nil
		}
	}

	return result
}

// extractKeeperDbFromConnection parses dbConnectionMethod and rbiSettings.sessionPersistence
// out of pamSettings.value[0].connection. Commander nests these KeeperDB settings inside
// connection, even though they're a separate keeper_db block in the Terraform schema.
func extractKeeperDbFromConnection(raw *utils.PamSettingsFieldValueResponse) *DatabaseKeeperDbResourceModel {
	if raw == nil || len(raw.Connection) == 0 {
		return nil
	}

	var parsed utils.DatabaseConnectionKeeperDbResponse
	if err := json.Unmarshal(raw.Connection, &parsed); err != nil {
		return nil
	}

	hasSessionPersistence := parsed.RbiSettings != nil && parsed.RbiSettings.SessionPersistence != ""
	if parsed.DbConnectionMethod == "" && !hasSessionPersistence {
		return nil
	}

	keeperDb := &DatabaseKeeperDbResourceModel{
		DbConnectionMethod: types.StringNull(),
		SessionPersistence: types.StringNull(),
	}
	if parsed.DbConnectionMethod != "" {
		keeperDb.DbConnectionMethod = types.StringValue(parsed.DbConnectionMethod)
	}
	if hasSessionPersistence {
		keeperDb.SessionPersistence = types.StringValue(parsed.RbiSettings.SessionPersistence)
	}
	return keeperDb
}

func keeperDbHasMaterialConfig(k *DatabaseKeeperDbResourceModel) bool {
	if k == nil {
		return false
	}
	hasMethod := !k.DbConnectionMethod.IsNull() && !k.DbConnectionMethod.IsUnknown() && strings.TrimSpace(k.DbConnectionMethod.ValueString()) != ""
	hasSession := !k.SessionPersistence.IsNull() && !k.SessionPersistence.IsUnknown() && strings.TrimSpace(k.SessionPersistence.ValueString()) != ""
	return hasMethod || hasSession
}

func connectionHasMaterialConfig(c *CommonPamSettingsConnectionResourceModel) bool {
	if c == nil {
		return false
	}
	if !c.Protocol.IsNull() && !c.Protocol.IsUnknown() && strings.TrimSpace(c.Protocol.ValueString()) != "" {
		return true
	}
	if !c.LaunchCredential.IsNull() && !c.LaunchCredential.IsUnknown() && strings.TrimSpace(c.LaunchCredential.ValueString()) != "" {
		return true
	}
	if !c.ConnectionPort.IsNull() && !c.ConnectionPort.IsUnknown() {
		return true
	}
	return c.Kubernetes != nil || c.Mysql != nil || c.PostgreSql != nil || c.SqlServer != nil ||
		c.Rdp != nil || c.Ssh != nil || c.Telnet != nil || c.Vnc != nil || c.MariaDb != nil || c.Oracle != nil
}

func tunnelHasMaterialConfig(t *CommonPamSettingsTunnelResourceModel) bool {
	if t == nil {
		return false
	}
	if !t.RemoteTargetPort.IsNull() && !t.RemoteTargetPort.IsUnknown() {
		return true
	}
	if !t.LocalPort.IsNull() && !t.LocalPort.IsUnknown() {
		return true
	}
	if !t.ReUsePort.IsNull() && !t.ReUsePort.IsUnknown() && t.ReUsePort.ValueBool() {
		return true
	}
	return !t.UseSpecifiedLocalPort.IsNull() && !t.UseSpecifiedLocalPort.IsUnknown() && t.UseSpecifiedLocalPort.ValueBool()
}

// extractTunnelFromResponse builds a CommonPamSettingsTunnelResourceModel from
// the pamSettings field value (portForward) and pamSettingsEnabled (tunneling).
func extractTunnelFromResponse(raw *utils.PamSettingsFieldValueResponse, pamEnabled *utils.PamSettingsEnabledResponse) *CommonPamSettingsTunnelResourceModel {
	hasTunnelingEnabled := pamEnabled != nil && pamEnabled.Tunneling != nil
	hasPortForward := raw != nil && raw.PortForward != nil

	if !hasTunnelingEnabled && !hasPortForward {
		return nil
	}

	tunnel := &CommonPamSettingsTunnelResourceModel{}

	if hasTunnelingEnabled {
		tunnel.Enable = types.BoolValue(*pamEnabled.Tunneling)
	} else {
		tunnel.Enable = types.BoolValue(false)
	}

	if hasPortForward {
		pf := raw.PortForward

		tunnel.RemoteTargetPort = parseStringToInt32(pf.Port)

		if pf.ReusePort != nil {
			tunnel.ReUsePort = types.BoolValue(*pf.ReusePort)
		} else {
			tunnel.ReUsePort = types.BoolNull()
		}

		if pf.UseSpecifiedLocalPort != nil {
			tunnel.UseSpecifiedLocalPort = types.BoolValue(*pf.UseSpecifiedLocalPort)
		} else {
			tunnel.UseSpecifiedLocalPort = types.BoolNull()
		}

		tunnel.LocalPort = parseStringToInt32(pf.LocalPort)
	} else {
		tunnel.RemoteTargetPort = types.Int32Null()
		tunnel.ReUsePort = types.BoolNull()
		tunnel.UseSpecifiedLocalPort = types.BoolNull()
		tunnel.LocalPort = types.Int32Null()
	}

	return tunnel
}

// parseStringToInt32 converts a string value (e.g. "1313") to types.Int32.
// Returns types.Int32Null() if the string is empty or not a valid integer.
func parseStringToInt32(s string) types.Int32 {
	s = strings.TrimSpace(s)
	if s == "" {
		return types.Int32Null()
	}
	parsed, err := strconv.ParseInt(s, 10, 32)
	if err != nil {
		return types.Int32Null()
	}
	return types.Int32Value(int32(parsed))
}

// normalizeConnectionJSON converts bare numeric JSON values to quoted strings
// for fields that Go response structs declare as string but the API may return
// as numbers (e.g. port, destPort, fontSize). colorDepth is handled per
// protocol: VNC declares it as string, RDP as int, so it is only coerced when
// protocol == "vnc".
func normalizeConnectionJSON(raw json.RawMessage) json.RawMessage {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return raw
	}

	stringFields := map[string]bool{
		"port": true, "destPort": true, "fontSize": true,
	}

	var protocol string
	if protocolRaw, ok := obj["protocol"]; ok {
		_ = json.Unmarshal(protocolRaw, &protocol)
	}
	if protocol == ConnectionProtocolVnc {
		stringFields["colorDepth"] = true
	}

	changed := false
	for key, val := range obj {
		if !stringFields[key] {
			continue
		}
		trimmed := strings.TrimSpace(string(val))
		if len(trimmed) > 0 && trimmed[0] >= '0' && trimmed[0] <= '9' {
			obj[key] = json.RawMessage(`"` + trimmed + `"`)
			changed = true
		}
	}

	if !changed {
		return raw
	}

	result, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return result
}

// unmarshalConnectionByProtocol performs a two-pass unmarshal on the raw
// connection JSON. First it peeks at the "protocol" field, then unmarshals
// into the correct per-protocol struct.
// The raw JSON is normalized before unmarshaling to handle numeric values
// that should be strings (e.g. port, destPort, colorDepth, fontSize).
// Returns the protocol string, the base response (for shared fields like port),
// and the typed per-protocol struct as an interface{}.
func unmarshalConnectionByProtocol(raw json.RawMessage) (string, *utils.PamSettingsConnectionBaseResponse, interface{}) {
	if len(raw) == 0 {
		return "", nil, nil
	}

	normalized := normalizeConnectionJSON(raw)

	var base utils.PamSettingsConnectionBaseResponse
	if err := json.Unmarshal(normalized, &base); err != nil {
		return "", nil, nil
	}

	switch base.Protocol {
	case ConnectionProtocolKubernetes:
		var k8s utils.KubernetesConnectionResponse
		if err := json.Unmarshal(normalized, &k8s); err != nil {
			return base.Protocol, &base, nil
		}
		return base.Protocol, &base, &k8s
	case ConnectionProtocolMysql, ConnectionProtocolPostgreSql, ConnectionProtocolSqlServer, ConnectionProtocolMariaDb, ConnectionProtocolOracle:
		var db utils.DatabaseConnectionResponse
		if err := json.Unmarshal(normalized, &db); err != nil {
			return base.Protocol, &base, nil
		}
		return base.Protocol, &base, &db
	case ConnectionProtocolRdp:
		var rdp utils.RdpConnectionResponse
		if err := json.Unmarshal(normalized, &rdp); err != nil {
			return base.Protocol, &base, nil
		}
		return base.Protocol, &base, &rdp
	case ConnectionProtocolSsh:
		var ssh utils.SshConnectionResponse
		if err := json.Unmarshal(normalized, &ssh); err != nil {
			return base.Protocol, &base, nil
		}
		return base.Protocol, &base, &ssh
	case ConnectionProtocolTelnet:
		var telnet utils.TelnetConnectionResponse
		if err := json.Unmarshal(normalized, &telnet); err != nil {
			return base.Protocol, &base, nil
		}
		return base.Protocol, &base, &telnet
	case ConnectionProtocolVnc:
		var vnc utils.VncConnectionResponse
		if err := json.Unmarshal(normalized, &vnc); err != nil {
			return base.Protocol, &base, nil
		}
		return base.Protocol, &base, &vnc
	default:
		return base.Protocol, &base, nil
	}
}

// extractConnectionFromResponse builds a CommonPamSettingsConnectionResourceModel
// from the API response fields.
func extractConnectionFromResponse(
	raw *utils.PamSettingsFieldValueResponse,
	pamEnabled *utils.PamSettingsEnabledResponse,
	creds *utils.AssociatedCredentialsResponse,
	dagDebug *utils.DagDebugResponse,
	existingState *CommonPamSettingsFieldResourceModel,
) *CommonPamSettingsConnectionResourceModel {
	hasConnectionEnabled := pamEnabled != nil && pamEnabled.Connections != nil
	hasConnectionData := raw != nil && len(raw.Connection) > 0

	if !hasConnectionEnabled && !hasConnectionData && (existingState == nil || existingState.Connection == nil) {
		return nil
	}

	conn := &CommonPamSettingsConnectionResourceModel{}

	if existingState != nil && existingState.Connection != nil {
		*conn = *existingState.Connection
	}

	if hasConnectionEnabled {
		conn.Enable = types.BoolValue(*pamEnabled.Connections)
	} else if hasConnectionData {
		conn.Enable = types.BoolValue(true)
	} else {
		conn.Enable = types.BoolValue(false)
	}

	if creds != nil && creds.LaunchCredential != nil && strings.TrimSpace(*creds.LaunchCredential) != "" {
		conn.LaunchCredential = types.StringValue(strings.TrimSpace(*creds.LaunchCredential))
	} else {
		conn.LaunchCredential = types.StringNull()
	}

	if hasConnectionData {
		protocol, base, typed := unmarshalConnectionByProtocol(raw.Connection)

		if protocol != "" {
			conn.Protocol = types.StringValue(protocol)
		}

		if base != nil && base.Port != "" {
			conn.ConnectionPort = parseStringToInt32(base.Port)
		}

		switch protocol {
		case ConnectionProtocolKubernetes:
			if k8s, ok := typed.(*utils.KubernetesConnectionResponse); ok {
				conn.Kubernetes = extractKubernetesFromResponse(k8s, pamEnabled, dagDebug)
			}
		case ConnectionProtocolMysql:
			if db, ok := typed.(*utils.DatabaseConnectionResponse); ok {
				conn.Mysql = extractDatabaseConnectionFromResponse(db, pamEnabled, dagDebug)
			}
		case ConnectionProtocolPostgreSql:
			if db, ok := typed.(*utils.DatabaseConnectionResponse); ok {
				conn.PostgreSql = extractDatabaseConnectionFromResponse(db, pamEnabled, dagDebug)
			}
		case ConnectionProtocolSqlServer:
			if db, ok := typed.(*utils.DatabaseConnectionResponse); ok {
				conn.SqlServer = extractDatabaseConnectionFromResponse(db, pamEnabled, dagDebug)
			}
		case ConnectionProtocolRdp:
			if rdp, ok := typed.(*utils.RdpConnectionResponse); ok {
				var existingRdp *ConnectionRdpModel
				if existingState != nil && existingState.Connection != nil {
					existingRdp = existingState.Connection.Rdp
				}
				conn.Rdp = extractRdpConnectionFromResponse(rdp, pamEnabled, existingRdp, dagDebug)
			}
		case ConnectionProtocolSsh:
			if ssh, ok := typed.(*utils.SshConnectionResponse); ok {
				conn.Ssh = extractSshConnectionFromResponse(ssh, pamEnabled, dagDebug)
			}
		case ConnectionProtocolTelnet:
			if telnet, ok := typed.(*utils.TelnetConnectionResponse); ok {
				conn.Telnet = extractTelnetConnectionFromResponse(telnet, pamEnabled, dagDebug)
			}
		case ConnectionProtocolVnc:
			if vnc, ok := typed.(*utils.VncConnectionResponse); ok {
				var existingVnc *ConnectionVncModel
				if existingState != nil && existingState.Connection != nil {
					existingVnc = existingState.Connection.Vnc
				}
				conn.Vnc = extractVncConnectionFromResponse(vnc, pamEnabled, existingVnc, dagDebug)
			}
		case ConnectionProtocolMariaDb:
			if db, ok := typed.(*utils.DatabaseConnectionResponse); ok {
				conn.MariaDb = extractMariaDbOracleDatabaseConnectionFromResponse(db, pamEnabled, dagDebug)
			}
		case ConnectionProtocolOracle:
			if db, ok := typed.(*utils.DatabaseConnectionResponse); ok {
				conn.Oracle = extractMariaDbOracleDatabaseConnectionFromResponse(db, pamEnabled, dagDebug)
			}
		}
	}

	return conn
}

// extractKubernetesFromResponse builds a ConnectionKubernetesModel from
// the per-protocol API struct.
func extractKubernetesFromResponse(
	k8sConn *utils.KubernetesConnectionResponse,
	pamEnabled *utils.PamSettingsEnabledResponse,
	dagDebug *utils.DagDebugResponse,
) *ConnectionKubernetesModel {
	k8s := &ConnectionKubernetesModel{}

	if pamEnabled != nil {
		k8s.SessionRecording = optionalBoolValue(pamEnabled.SessionRecording)
		k8s.TypescriptRecording = optionalBoolValue(pamEnabled.TypescriptRecording)
	} else {
		k8s.SessionRecording = types.BoolNull()
		k8s.TypescriptRecording = types.BoolNull()
	}

	if dagDebug != nil && dagDebug.VertexContent != nil {
		k8s.RotateOnTermination = optionalBoolValue(dagDebug.VertexContent.RotateOnTermination)
	} else {
		k8s.RotateOnTermination = types.BoolNull()
	}

	if k8sConn != nil {
		k8s.RecordingIncludeKeys = optionalBoolValue(k8sConn.RecordingIncludeKeys)
		k8s.AllowSupplyUser = optionalBoolValue(k8sConn.AllowSupplyUser)
		k8s.UseSSL = optionalBoolValue(k8sConn.UseSSL)
		k8s.IgnoreCert = optionalBoolValue(k8sConn.IgnoreCert)
		k8s.ReadOnly = optionalBoolValue(k8sConn.ReadOnly)
		k8s.CaCert = utils.StringOrNull(k8sConn.CaCert)
		k8s.ClientCert = utils.StringOrNull(k8sConn.ClientCert)
		k8s.ClientKey = utils.StringOrNull(k8sConn.ClientKey)
		k8s.Namespace = utils.StringOrNull(k8sConn.Namespace)
		k8s.Pod = utils.StringOrNull(k8sConn.Pod)
		k8s.Container = utils.StringOrNull(k8sConn.Container)
		k8s.Command = utils.StringOrNull(k8sConn.Command)
		k8s.ColorScheme = utils.StringOrNull(k8sConn.ColorScheme)
		k8s.FontName = utils.StringOrNull(k8sConn.FontName)
		k8s.FontSize = parseStringToInt32(k8sConn.FontSize)
		k8s.Scrollback = types.Int32Value(int32(k8sConn.Scrollback))
		k8s.Backspace = utils.StringOrNull(k8sConn.Backspace)
	}

	return k8s
}

// extractDatabaseConnectionFromResponse builds a ConnectionDatabaseModel from
// the DatabaseConnectionResponse API struct. Used for mysql, postgresql, sql-server.
func extractDatabaseConnectionFromResponse(dbConn *utils.DatabaseConnectionResponse, pamEnabled *utils.PamSettingsEnabledResponse, dagDebug *utils.DagDebugResponse) *ConnectionDatabaseModel {
	db := &ConnectionDatabaseModel{}

	if pamEnabled != nil {
		db.SessionRecording = optionalBoolValue(pamEnabled.SessionRecording)
		db.TypescriptRecording = optionalBoolValue(pamEnabled.TypescriptRecording)
	} else {
		db.SessionRecording = types.BoolNull()
		db.TypescriptRecording = types.BoolNull()
	}

	if dagDebug != nil && dagDebug.VertexContent != nil {
		db.RotateOnTermination = optionalBoolValue(dagDebug.VertexContent.RotateOnTermination)
	} else {
		db.RotateOnTermination = types.BoolNull()
	}

	if dbConn == nil {
		return db
	}

	db.AllowSupplyUser = optionalBoolValue(dbConn.AllowSupplyUser)
	db.RecordingIncludeKeys = optionalBoolValue(dbConn.RecordingIncludeKeys)
	db.ReadOnly = optionalBoolValue(dbConn.ReadOnly)
	db.DisableCopy = optionalBoolValueWithDefault(dbConn.DisableCopy)
	db.DisablePaste = optionalBoolValueWithDefault(dbConn.DisablePaste)
	db.ClipboardDataSizeLimit = ClipboardDataSizeLimitFromBytes(dbConn.ClipboardBufferSize)
	db.DisableCsvExport = optionalBoolValueWithDefault(dbConn.DisableCsvExport)
	db.DisableCsvImport = optionalBoolValueWithDefault(dbConn.DisableCsvImport)
	db.Database = utils.StringOrNull(dbConn.Database)
	db.ColorScheme = utils.StringOrNull(dbConn.ColorScheme)
	db.FontName = utils.StringOrNull(dbConn.FontName)
	db.FontSize = parseStringToInt32(dbConn.FontSize)
	db.Scrollback = types.Int32Value(int32(dbConn.Scrollback))

	return db
}

// extractMariaDbOracleDatabaseConnectionFromResponse builds a
// ConnectionMariaDbOracleDatabaseModel from the API response. Shared by mariadb and
// oracle protocols, which have an identical wire shape.
func extractMariaDbOracleDatabaseConnectionFromResponse(dbConn *utils.DatabaseConnectionResponse, pamEnabled *utils.PamSettingsEnabledResponse, dagDebug *utils.DagDebugResponse) *ConnectionMariaDbOracleDatabaseModel {
	db := &ConnectionMariaDbOracleDatabaseModel{}

	if pamEnabled != nil {
		db.SessionRecording = optionalBoolValue(pamEnabled.SessionRecording)
	} else {
		db.SessionRecording = types.BoolNull()
	}

	if dagDebug != nil && dagDebug.VertexContent != nil {
		db.RotateOnTermination = optionalBoolValue(dagDebug.VertexContent.RotateOnTermination)
	} else {
		db.RotateOnTermination = types.BoolNull()
	}

	if dbConn == nil {
		return db
	}

	db.AllowSupplyUser = optionalBoolValue(dbConn.AllowSupplyUser)
	db.RecordingIncludeKeys = optionalBoolValue(dbConn.RecordingIncludeKeys)
	db.DisableCopy = optionalBoolValueWithDefault(dbConn.DisableCopy)
	db.DisablePaste = optionalBoolValueWithDefault(dbConn.DisablePaste)
	db.ClipboardDataSizeLimit = ClipboardDataSizeLimitFromBytes(dbConn.ClipboardBufferSize)
	db.DisableCsvExport = optionalBoolValueWithDefault(dbConn.DisableCsvExport)
	db.DisableCsvImport = optionalBoolValueWithDefault(dbConn.DisableCsvImport)
	db.Database = utils.StringOrNull(dbConn.Database)

	return db
}

// extractRdpConnectionFromResponse builds a ConnectionRdpModel from the API response.
func extractRdpConnectionFromResponse(rdpConn *utils.RdpConnectionResponse, pamEnabled *utils.PamSettingsEnabledResponse, existingRdp *ConnectionRdpModel, dagDebug *utils.DagDebugResponse) *ConnectionRdpModel {
	rdp := &ConnectionRdpModel{}

	if pamEnabled != nil {
		rdp.SessionRecording = optionalBoolValue(pamEnabled.SessionRecording)
	} else {
		rdp.SessionRecording = types.BoolNull()
	}

	if rdpConn == nil {
		// Preserve prior state for fields the API may omit (defaults or UI-only
		// toggles like "Disable Dynamic Resizing" for ResizeMethod) so a missing
		// rdp connection block does not produce a spurious plan diff.
		if existingRdp != nil {
			rdp.ColorDepth = existingRdp.ColorDepth
			rdp.ServerLayout = existingRdp.ServerLayout
			rdp.ResizeMethod = existingRdp.ResizeMethod
		}
		return rdp
	}

	if dagDebug != nil && dagDebug.VertexContent != nil {
		rdp.RotateOnTermination = optionalBoolValue(dagDebug.VertexContent.RotateOnTermination)
	} else {
		rdp.RotateOnTermination = types.BoolNull()
	}

	if rdpConn.ColorDepth > 0 {
		rdp.ColorDepth = types.Int32Value(int32(rdpConn.ColorDepth))
	} else if existingRdp != nil {
		rdp.ColorDepth = existingRdp.ColorDepth
	} else {
		rdp.ColorDepth = types.Int32Null()
	}

	if strings.TrimSpace(rdpConn.ServerLayout) != "" {
		rdp.ServerLayout = types.StringValue(rdpConn.ServerLayout)
	} else if existingRdp != nil {
		rdp.ServerLayout = existingRdp.ServerLayout
	} else {
		rdp.ServerLayout = types.StringNull()
	}

	rdp.RecordingIncludeKeys = optionalBoolValue(rdpConn.RecordingIncludeKeys)
	rdp.AllowSupplyUser = optionalBoolValue(rdpConn.AllowSupplyUser)
	rdp.IgnoreCert = optionalBoolValue(rdpConn.IgnoreCert)
	rdp.EnableFullWindowDrag = optionalBoolValue(rdpConn.EnableFullWindowDrag)
	rdp.EnableWallpaper = optionalBoolValue(rdpConn.EnableWallpaper)
	rdp.EnableTheming = optionalBoolValue(rdpConn.EnableTheming)
	rdp.EnableFontSmoothing = optionalBoolValue(rdpConn.EnableFontSmoothing)
	rdp.EnableDesktopComposition = optionalBoolValue(rdpConn.EnableDesktopComposition)
	rdp.EnableMenuAnimations = optionalBoolValue(rdpConn.EnableMenuAnimations)
	rdp.DisableBitmapCaching = optionalBoolValue(rdpConn.DisableBitmapCaching)
	rdp.DisableOffscreenCaching = optionalBoolValue(rdpConn.DisableOffscreenCaching)
	rdp.DisableGlyphCaching = optionalBoolValue(rdpConn.DisableGlyphCaching)
	rdp.ConsoleAudio = optionalBoolValue(rdpConn.ConsoleAudio)
	rdp.DisableAudio = optionalBoolValue(rdpConn.DisableAudio)
	rdp.EnableAudioInput = optionalBoolValue(rdpConn.EnableAudioInput)
	rdp.EnablePrinting = optionalBoolValue(rdpConn.EnablePrinting)
	rdp.ForceLossless = optionalBoolValue(rdpConn.ForceLossless)
	rdp.ReadOnly = optionalBoolValue(rdpConn.ReadOnly)
	rdp.EnableTouch = optionalBoolValue(rdpConn.EnableTouch)
	rdp.Console = optionalBoolValue(rdpConn.Console)
	rdp.DisableAuth = optionalBoolValue(rdpConn.DisableAuth)
	rdp.DisableCopy = optionalBoolValueWithDefault(rdpConn.DisableCopy)
	rdp.DisablePaste = optionalBoolValueWithDefault(rdpConn.DisablePaste)
	rdp.ClipboardDataSizeLimit = ClipboardDataSizeLimitFromBytes(rdpConn.ClipboardBufferSize)

	rdp.NormalizeClipboard = utils.StringOrNull(rdpConn.NormalizeClipboard)
	rdp.Security = utils.StringOrNull(rdpConn.Security)
	rdp.LoadBalanceInfo = utils.StringOrNull(rdpConn.LoadBalanceInfo)
	rdp.PreconnectionId = utils.StringOrNull(rdpConn.PreconnectionId)
	rdp.PreconnectionBlob = utils.StringOrNull(rdpConn.PreconnectionBlob)
	rdp.RedirectedPrinterName = utils.StringOrNull(rdpConn.RedirectedPrinterName)
	rdp.RemoteApp = utils.StringOrNull(rdpConn.RemoteApp)
	rdp.RemoteAppDir = utils.StringOrNull(rdpConn.RemoteAppDir)
	rdp.RemoteAppArgs = utils.StringOrNull(rdpConn.RemoteAppArgs)
	rdp.Timezone = utils.StringOrNull(rdpConn.Timezone)
	rdp.ClientName = utils.StringOrNull(rdpConn.ClientName)
	rdp.InitialProgram = utils.StringOrNull(rdpConn.InitialProgram)
	rdp.DriveRedirectionMode = utils.StringOrNull(rdpConn.DriveRedirectionPath)

	// resizeMethod is coupled to the UI's "Disable Dynamic Resizing" checkbox,
	// which is not a real API field. When that checkbox is enabled in the UI,
	// the API omits resizeMethod from the response. To avoid a phantom plan diff
	// in that case, fall back to the prior state value when the API value is empty.
	if strings.TrimSpace(rdpConn.ResizeMethod) != "" {
		rdp.ResizeMethod = types.StringValue(rdpConn.ResizeMethod)
	} else if existingRdp != nil {
		rdp.ResizeMethod = existingRdp.ResizeMethod
	} else {
		rdp.ResizeMethod = types.StringNull()
	}

	if rdpConn.Dpi > 0 {
		rdp.Dpi = types.Int32Value(int32(rdpConn.Dpi))
	} else {
		rdp.Dpi = types.Int32Null()
	}
	if rdpConn.Height > 0 {
		rdp.Height = types.Int32Value(int32(rdpConn.Height))
	} else {
		rdp.Height = types.Int32Null()
	}
	if rdpConn.Width > 0 {
		rdp.Width = types.Int32Value(int32(rdpConn.Width))
	} else {
		rdp.Width = types.Int32Null()
	}

	if rdpConn.Sftp != nil {
		rdp.Sftp = extractSftpFromResponse(rdpConn.Sftp)
	}

	return rdp
}

func extractSftpFromResponse(s *utils.SftpResponse) *ConnectionSftpModel {
	sftp := &ConnectionSftpModel{}
	sftp.EnableSftp = optionalBoolValue(s.EnableSftp)
	sftp.SftpResourceUid = utils.StringOrNull(s.SftpResourceUid)
	sftp.SftpUserUid = utils.StringOrNull(s.SftpUserUid)
	sftp.SftpDirectory = utils.StringOrNull(s.SftpDirectory)
	if s.SftpServerAliveInterval > 0 {
		sftp.SftpServerAliveInterval = types.Int32Value(int32(s.SftpServerAliveInterval))
	} else {
		sftp.SftpServerAliveInterval = types.Int32Null()
	}
	return sftp
}

func optionalBoolValueWithDefault(b *bool) types.Bool {
	if b == nil {
		return types.BoolValue(false)
	}
	return types.BoolValue(*b)
}

func optionalBoolValue(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

// extractAdminCredential returns the adminCredential value from
// associatedCredentials, or "" if not set.
func extractAdminCredential(creds *utils.AssociatedCredentialsResponse) string {
	if creds == nil || creds.AdminCredential == nil {
		return ""
	}
	return strings.TrimSpace(*creds.AdminCredential)
}

// extractConfigurationFromDagDebug finds the "link" edge in dagDebug.all_edges
// and returns its head_uid, which is the configuration UID.
func extractConfigurationFromDagDebug(dagDebug *utils.DagDebugResponse) string {
	if dagDebug == nil {
		return ""
	}
	for _, edge := range dagDebug.AllEdges {
		if edge.Type == "link" {
			return strings.TrimSpace(edge.HeadUID)
		}
	}
	return ""
}

// ValidatePamSettingsFieldsNotRemoved checks that the pam_settings block and
// its configuration / administrative_credentials attributes are not removed
// once they have been set. Users may change the values but may not remove them.
//
// With SingleNestedBlock, removing the block from HCL may result in a non-nil
// struct with all-null fields rather than a nil pointer, so we check both cases:
// planPamSettings == nil OR the individual attribute is null/empty.
func ValidatePamSettingsFieldsNotRemoved(planPamSettings, statePamSettings *CommonPamSettingsFieldResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	if statePamSettings == nil {
		return diags
	}

	stateConfigSet := !statePamSettings.Configuration.IsNull() &&
		!statePamSettings.Configuration.IsUnknown() &&
		statePamSettings.Configuration.ValueString() != ""

	stateAdminCredSet := !statePamSettings.AdministrativeCredentials.IsNull() &&
		!statePamSettings.AdministrativeCredentials.IsUnknown() &&
		statePamSettings.AdministrativeCredentials.ValueString() != ""

	if !stateConfigSet && !stateAdminCredSet {
		return diags
	}

	planConfigRemoved := planPamSettings == nil ||
		planPamSettings.Configuration.IsNull() ||
		planPamSettings.Configuration.IsUnknown() ||
		planPamSettings.Configuration.ValueString() == ""

	planAdminCredRemoved := planPamSettings == nil ||
		planPamSettings.AdministrativeCredentials.IsNull() ||
		planPamSettings.AdministrativeCredentials.IsUnknown() ||
		planPamSettings.AdministrativeCredentials.ValueString() == ""

	if stateConfigSet && planConfigRemoved {
		diags.AddError(
			"Cannot Remove PAM Settings Configuration",
			"The pam_settings block cannot be removed once configuration has been set. "+
				"You may change the configuration value, but it cannot be removed.",
		)
	}

	if stateAdminCredSet && planAdminCredRemoved {
		diags.AddError(
			"Cannot Remove PAM Settings Administrative Credentials",
			"The administrative_credentials attribute cannot be removed once it has been set. "+
				"You may change the value, but it cannot be removed.",
		)
	}

	return diags
}

// ApplyPamSettings applies tunnel/connection settings and then persists the
// full pamSettings JSON via recordUpdateCmd (CmdRecordUpdate for classic,
// CmdNsfRecordUpdate for nested-shared records). Callers choose the command;
// the rest of the PAM CLI surface is shared across both record styles.
func ApplyPamSettings(ctx context.Context, apiManager *api.ApiManager, recordUpdateCmd, recordUID string, pamSettings *CommonPamSettingsFieldResourceModel, statePamSettings *CommonPamSettingsFieldResourceModel) error {
	if pamSettings == nil || pamSettings.Configuration.IsNull() || pamSettings.Configuration.IsUnknown() || pamSettings.Configuration.ValueString() == "" {
		return nil
	}

	configuration := pamSettings.Configuration.ValueString()

	// JIT: written before the tunnel/connection edits, so that when those edits
	// change anything the main DAG entry ends up newest again (see jit.go).
	// `pam connection jit` requires an existing configuration link.
	var stateJit *CommonPamSettingsJitResourceModel
	if statePamSettings != nil {
		stateJit = statePamSettings.Jit
	}
	if JitSettingsNeedApply(pamSettings.Jit, stateJit) {
		if !configurationLinked(statePamSettings, configuration) {
			if err := applyPamConfiguration(ctx, apiManager, recordUID, configuration, pamSettings.AdministrativeCredentials.ValueString()); err != nil {
				return err
			}
		}
		if err := applyPamJitSettings(ctx, apiManager, recordUID, configuration, pamSettings.Jit, stateJit); err != nil {
			return err
		}
	}

	// Tunnel: apply settings if present in plan, or disable if it was
	// removed from the plan and was previously enabled in state.
	// Skip the disable call if tunnel was already disabled (avoid redundant API call).
	if pamSettings.Tunnel != nil {
		if err := applyPamTunnelSettings(ctx, apiManager, recordUID, configuration, pamSettings.Tunnel); err != nil {
			return err
		}
	} else if statePamSettings != nil && statePamSettings.Tunnel != nil &&
		!statePamSettings.Tunnel.Enable.IsNull() && !statePamSettings.Tunnel.Enable.IsUnknown() && statePamSettings.Tunnel.Enable.ValueBool() {
		if err := disablePamTunneling(ctx, apiManager, recordUID, configuration); err != nil {
			return err
		}
	}

	// Connection: apply settings if present in plan, or disable if it was
	// removed from the plan and was previously enabled in state.
	// Skip the disable call if connection was already disabled (avoid redundant API call).
	if pamSettings.Connection != nil {
		if err := runPamConnectionEditCommand(ctx, apiManager, recordUID, configuration, pamSettings.AdministrativeCredentials, pamSettings.Connection); err != nil {
			return err
		}
	} else if statePamSettings != nil && statePamSettings.Connection != nil &&
		!statePamSettings.Connection.Enable.IsNull() && !statePamSettings.Connection.Enable.IsUnknown() && statePamSettings.Connection.Enable.ValueBool() {
		if err := disablePamConnection(ctx, apiManager, recordUID, configuration, pamSettings.AdministrativeCredentials); err != nil {
			return err
		}
	}

	// When neither tunnel nor connection is present in plan or state,
	// apply only the configuration and admin credential linkage.
	if pamSettings.Tunnel == nil && pamSettings.Connection == nil && (statePamSettings == nil || (statePamSettings.Tunnel == nil && statePamSettings.Connection == nil)) {
		if err := applyPamConfiguration(ctx, apiManager, recordUID, configuration, pamSettings.AdministrativeCredentials.ValueString()); err != nil {
			return err
		}
	}

	// KeeperAI: written after the tunnel/connection edits, once the record is
	// linked to the configuration (see ai.go).
	var stateAi *CommonPamSettingsAiResourceModel
	if statePamSettings != nil {
		stateAi = statePamSettings.Ai
	}
	if AiSettingsNeedApply(pamSettings.Ai, stateAi) {
		if err := applyPamAiSettings(ctx, apiManager, recordUID, configuration, pamSettings.Ai, stateAi); err != nil {
			return err
		}
	}

	// Workflow: stored by the Keeper router, independent of the DAG (see
	// workflow.go). ApplyWorkflow updates pamSettings.Workflow in place with
	// the stored values; the pointer is shared with the caller's typed plan.
	var stateWorkflow *PamWorkflowModel
	if statePamSettings != nil {
		stateWorkflow = statePamSettings.Workflow
	}
	if err := ApplyWorkflow(ctx, apiManager, recordUID, pamSettings.Workflow, stateWorkflow); err != nil {
		return err
	}

	return applyPamSettingsFieldUpdate(ctx, apiManager, recordUpdateCmd, recordUID, pamSettings)
}

// applyPamConfiguration applies only the configuration via `pam connection edit`
// when no tunnel or connection block is present.
func applyPamConfiguration(ctx context.Context, apiManager *api.ApiManager, recordUID string, configuration string, adminCredential string) error {
	parts := []string{
		utils.CmdPamConnectionEdit,
		fmt.Sprintf("'%s'", recordUID),
		utils.FlagArg(utils.FlagConfiguration, configuration),
	}

	if adminCredential != "" {
		parts = append(parts, utils.FlagArg(utils.FlagAdminCredential, adminCredential))
	}

	command := strings.Join(parts, " ")
	_, err := apiManager.ExecuteCommand(ctx, command, utils.ErrSummaryApplyPamSettingsFailed)
	return err
}

// disablePamTunneling runs `pam tunnel edit` with --disable-tunneling when the
// tunnel block has been removed from the plan but was present in state.
func disablePamTunneling(ctx context.Context, apiManager *api.ApiManager, recordUID string, configuration string) error {
	command := strings.Join([]string{
		utils.CmdPamTunnelEdit,
		fmt.Sprintf("'%s'", recordUID),
		utils.FlagArg(utils.FlagConfiguration, configuration),
		utils.FlagDisableTunneling,
	}, " ")
	_, err := apiManager.ExecuteCommand(ctx, command, utils.ErrSummaryApplyPamTunnelSettingsFailed)
	return err
}

// disablePamConnection runs `pam connection edit` with --connections=off when
// the connection block has been removed from the plan but was present in state.
func disablePamConnection(ctx context.Context, apiManager *api.ApiManager, recordUID string, configuration string, adminCredentials types.String) error {
	parts := []string{
		utils.CmdPamConnectionEdit,
		fmt.Sprintf("'%s'", recordUID),
		utils.FlagArg(utils.FlagConfiguration, configuration),
		fmt.Sprintf("%s=%s", utils.FlagConnections, utils.ValueOff),
	}
	if !adminCredentials.IsNull() && !adminCredentials.IsUnknown() {
		parts = append(parts, utils.FlagArg(utils.FlagAdminCredential, adminCredentials.ValueString()))
	}
	command := strings.Join(parts, " ")
	_, err := apiManager.ExecuteCommand(ctx, command, utils.ErrSummaryApplyPamConnectionSettingsFailed)
	return err
}

// applyPamSettingsFieldUpdate runs a single record-update / nsf-record-update
// with the COMPLETE pamSettings JSON containing all top-level keys
// (allowSupplyHost, portForward, connection). The CLI replaces the entire
// pamSettings field value, so every key must be present to avoid wiping
// sibling data. recordUpdateCmd is CmdRecordUpdate or CmdNsfRecordUpdate.
func applyPamSettingsFieldUpdate(ctx context.Context, apiManager *api.ApiManager, recordUpdateCmd, recordUID string, pamSettings *CommonPamSettingsFieldResourceModel) error {
	pamJSON := buildFullPamSettingsJSON(pamSettings)
	if pamJSON == "" {
		return nil
	}

	command := fmt.Sprintf("%s %s='%s' '%s=$JSON:%s'",
		recordUpdateCmd,
		utils.FlagRecord,
		recordUID,
		utils.FlagPamSettings,
		pamJSON,
	)
	_, err := apiManager.ExecuteCommand(ctx, command, utils.ErrSummaryApplyPamConnectionFieldUpdateFailed)
	return err
}

// applyPamTunnelSettings builds and executes a `pam tunnel edit` command.
//
// CLI pattern:
//
//	pam tunnel edit '<recordUID>' --configuration '<config>'
//	  [--enable-tunneling | --disable-tunneling]
//	  [--tunneling-override-port <port> | --remove-tunneling-override-port]
func applyPamTunnelSettings(ctx context.Context, apiManager *api.ApiManager, recordUID string, configuration string, tunnel *CommonPamSettingsTunnelResourceModel) error {
	parts := []string{
		utils.CmdPamTunnelEdit,
		fmt.Sprintf("'%s'", recordUID),
		utils.FlagArg(utils.FlagConfiguration, configuration),
	}

	if !tunnel.Enable.IsNull() && !tunnel.Enable.IsUnknown() && tunnel.Enable.ValueBool() {
		parts = append(parts, utils.FlagEnableTunneling)
	} else {
		parts = append(parts, utils.FlagDisableTunneling)
	}

	if !tunnel.RemoteTargetPort.IsNull() && !tunnel.RemoteTargetPort.IsUnknown() {
		parts = append(parts, fmt.Sprintf("%s %d", utils.FlagTunnelingOverridePort, tunnel.RemoteTargetPort.ValueInt32()))
	} else {
		parts = append(parts, utils.FlagRemoveTunnelingOverridePort)
	}

	command := strings.Join(parts, " ")
	_, err := apiManager.ExecuteCommand(ctx, command, utils.ErrSummaryApplyPamTunnelSettingsFailed)
	return err
}

// runPamConnectionEditCommand builds and executes:
//
//	pam connection edit '<recordUID>' --configuration '<config>'
//	  --connections=on|off --connections-recording=on|off
//	  --typescript-recording=on|off --key-events=on|off
//	  --protocol=<protocol> [--launch-user <uid>] [--admin-user <uid>]
func runPamConnectionEditCommand(ctx context.Context, apiManager *api.ApiManager, recordUID string, configuration string, adminCredentials types.String, connection *CommonPamSettingsConnectionResourceModel) error {
	parts := []string{
		utils.CmdPamConnectionEdit,
		fmt.Sprintf("'%s'", recordUID),
		utils.FlagArg(utils.FlagConfiguration, configuration),
	}

	parts = append(parts, fmt.Sprintf("%s=%s", utils.FlagConnections, boolToOnOff(connection.Enable)))

	if !connection.Protocol.IsNull() && !connection.Protocol.IsUnknown() {
		parts = append(parts, fmt.Sprintf("%s=%s", utils.FlagProtocol, connection.Protocol.ValueString()))
	}

	switch {
	case connection.Kubernetes != nil:
		k := connection.Kubernetes
		AppendOptionalOnOffFlag(&parts, utils.FlagConnectionsRecording, k.SessionRecording)
		AppendOptionalOnOffFlag(&parts, utils.FlagTypescriptRecording, k.TypescriptRecording)
		AppendOptionalOnOffFlag(&parts, utils.FlagKeyEvents, k.RecordingIncludeKeys)
		AppendOptionalOnOffFlag(&parts, utils.FlagRotateOnTermination, k.RotateOnTermination)
	case connection.Mysql != nil:
		db := connection.Mysql
		AppendOptionalOnOffFlag(&parts, utils.FlagConnectionsRecording, db.SessionRecording)
		AppendOptionalOnOffFlag(&parts, utils.FlagTypescriptRecording, db.TypescriptRecording)
		AppendOptionalOnOffFlag(&parts, utils.FlagKeyEvents, db.RecordingIncludeKeys)
		AppendOptionalOnOffFlag(&parts, utils.FlagRotateOnTermination, db.RotateOnTermination)
	case connection.PostgreSql != nil:
		db := connection.PostgreSql
		AppendOptionalOnOffFlag(&parts, utils.FlagConnectionsRecording, db.SessionRecording)
		AppendOptionalOnOffFlag(&parts, utils.FlagTypescriptRecording, db.TypescriptRecording)
		AppendOptionalOnOffFlag(&parts, utils.FlagKeyEvents, db.RecordingIncludeKeys)
		AppendOptionalOnOffFlag(&parts, utils.FlagRotateOnTermination, db.RotateOnTermination)
	case connection.SqlServer != nil:
		db := connection.SqlServer
		AppendOptionalOnOffFlag(&parts, utils.FlagConnectionsRecording, db.SessionRecording)
		AppendOptionalOnOffFlag(&parts, utils.FlagTypescriptRecording, db.TypescriptRecording)
		AppendOptionalOnOffFlag(&parts, utils.FlagKeyEvents, db.RecordingIncludeKeys)
		AppendOptionalOnOffFlag(&parts, utils.FlagRotateOnTermination, db.RotateOnTermination)
	case connection.Rdp != nil:
		rdp := connection.Rdp
		AppendOptionalOnOffFlag(&parts, utils.FlagConnectionsRecording, rdp.SessionRecording)
		AppendOptionalOnOffFlag(&parts, utils.FlagKeyEvents, rdp.RecordingIncludeKeys)
		AppendOptionalOnOffFlag(&parts, utils.FlagRotateOnTermination, rdp.RotateOnTermination)
	case connection.Ssh != nil:
		ssh := connection.Ssh
		AppendOptionalOnOffFlag(&parts, utils.FlagConnectionsRecording, ssh.SessionRecording)
		AppendOptionalOnOffFlag(&parts, utils.FlagTypescriptRecording, ssh.TypescriptRecording)
		AppendOptionalOnOffFlag(&parts, utils.FlagKeyEvents, ssh.RecordingIncludeKeys)
		AppendOptionalOnOffFlag(&parts, utils.FlagRotateOnTermination, ssh.RotateOnTermination)
	case connection.Telnet != nil:
		telnet := connection.Telnet
		AppendOptionalOnOffFlag(&parts, utils.FlagConnectionsRecording, telnet.SessionRecording)
		AppendOptionalOnOffFlag(&parts, utils.FlagTypescriptRecording, telnet.TypescriptRecording)
		AppendOptionalOnOffFlag(&parts, utils.FlagKeyEvents, telnet.RecordingIncludeKeys)
		AppendOptionalOnOffFlag(&parts, utils.FlagRotateOnTermination, telnet.RotateOnTermination)
	case connection.Vnc != nil:
		vnc := connection.Vnc
		AppendOptionalOnOffFlag(&parts, utils.FlagConnectionsRecording, vnc.SessionRecording)
		AppendOptionalOnOffFlag(&parts, utils.FlagKeyEvents, vnc.RecordingIncludeKeys)
		AppendOptionalOnOffFlag(&parts, utils.FlagRotateOnTermination, vnc.RotateOnTermination)
	case connection.MariaDb != nil, connection.Oracle != nil:
		db := connection.MariaDb
		if db == nil {
			db = connection.Oracle
		}
		AppendOptionalOnOffFlag(&parts, utils.FlagConnectionsRecording, db.SessionRecording)
		AppendOptionalOnOffFlag(&parts, utils.FlagKeyEvents, db.RecordingIncludeKeys)
		AppendOptionalOnOffFlag(&parts, utils.FlagRotateOnTermination, db.RotateOnTermination)
	}

	if !connection.LaunchCredential.IsNull() && !connection.LaunchCredential.IsUnknown() {
		parts = append(parts, utils.FlagArg(utils.FlagLaunchCredential, connection.LaunchCredential.ValueString()))
	}

	if !adminCredentials.IsNull() && !adminCredentials.IsUnknown() {
		parts = append(parts, utils.FlagArg(utils.FlagAdminCredential, adminCredentials.ValueString()))
	}

	command := strings.Join(parts, " ")
	_, err := apiManager.ExecuteCommand(ctx, command, utils.ErrSummaryApplyPamConnectionSettingsFailed)
	return err
}

func boolToOnOff(b types.Bool) string {
	if !b.IsNull() && !b.IsUnknown() && b.ValueBool() {
		return utils.ValueOn
	}
	return utils.ValueOff
}

// buildFullPamSettingsJSON constructs the complete pamSettings JSON for
// record-update. The CLI replaces the entire field value, so all top-level
// keys (allowSupplyHost, portForward, connection) must be present.
func buildFullPamSettingsJSON(pamSettings *CommonPamSettingsFieldResourceModel) string {
	if pamSettings == nil {
		return ""
	}

	root := map[string]interface{}{
		"allowSupplyHost": !pamSettings.AllowSupplyHost.IsNull() && !pamSettings.AllowSupplyHost.IsUnknown() && pamSettings.AllowSupplyHost.ValueBool(),
	}

	if pamSettings.Tunnel != nil {
		root["portForward"] = buildPortForwardMap(pamSettings.Tunnel)
	} else {
		root["portForward"] = map[string]interface{}{}
	}

	connMap := map[string]interface{}{}
	if pamSettings.Connection != nil {
		if m := buildConnectionMap(pamSettings.Connection); m != nil {
			connMap = m
		}
	}
	applyKeeperDbToConnectionMap(connMap, pamSettings.KeeperDB)
	root["connection"] = connMap

	b, err := json.Marshal(root)
	if err != nil {
		return ""
	}
	return string(b)
}

// applyKeeperDbToConnectionMap merges dbConnectionMethod and rbiSettings.sessionPersistence
// (from the keeper_db block) into connMap. Commander nests these KeeperDB settings inside
// pamSettings.connection, even though they're a separate keeper_db block in the Terraform
// schema.
func applyKeeperDbToConnectionMap(connMap map[string]interface{}, keeperDb *DatabaseKeeperDbResourceModel) {
	if keeperDb == nil {
		return
	}
	if !keeperDb.DbConnectionMethod.IsNull() && !keeperDb.DbConnectionMethod.IsUnknown() {
		connMap["dbConnectionMethod"] = keeperDb.DbConnectionMethod.ValueString()
	}
	if !keeperDb.SessionPersistence.IsNull() && !keeperDb.SessionPersistence.IsUnknown() {
		connMap["rbiSettings"] = map[string]interface{}{
			"sessionPersistence": keeperDb.SessionPersistence.ValueString(),
		}
	}
}

func buildPortForwardMap(tunnel *CommonPamSettingsTunnelResourceModel) map[string]interface{} {
	pf := map[string]interface{}{}

	if !tunnel.RemoteTargetPort.IsNull() && !tunnel.RemoteTargetPort.IsUnknown() {
		pf["port"] = fmt.Sprintf("%d", tunnel.RemoteTargetPort.ValueInt32())
	} else {
		pf["port"] = ""
	}

	if !tunnel.ReUsePort.IsNull() && !tunnel.ReUsePort.IsUnknown() {
		pf["reusePort"] = tunnel.ReUsePort.ValueBool()
	}

	if !tunnel.UseSpecifiedLocalPort.IsNull() && !tunnel.UseSpecifiedLocalPort.IsUnknown() {
		pf["useSpecifiedLocalPort"] = tunnel.UseSpecifiedLocalPort.ValueBool()
	}

	if !tunnel.LocalPort.IsNull() && !tunnel.LocalPort.IsUnknown() {
		pf["localPort"] = fmt.Sprintf("%d", tunnel.LocalPort.ValueInt32())
	} else {
		pf["localPort"] = ""
	}

	return pf
}

func buildConnectionMap(connection *CommonPamSettingsConnectionResourceModel) map[string]interface{} {
	if connection == nil {
		return nil
	}

	protocol := connection.Protocol.ValueString()

	switch protocol {
	case ConnectionProtocolKubernetes:
		return buildKubernetesConnectionMap(connection)
	case ConnectionProtocolMysql:
		return buildDatabaseConnectionMap(connection, connection.Mysql)
	case ConnectionProtocolPostgreSql:
		return buildDatabaseConnectionMap(connection, connection.PostgreSql)
	case ConnectionProtocolSqlServer:
		return buildDatabaseConnectionMap(connection, connection.SqlServer)
	case ConnectionProtocolRdp:
		return buildRdpConnectionMap(connection)
	case ConnectionProtocolSsh:
		return buildSshConnectionMap(connection)
	case ConnectionProtocolTelnet:
		return buildTelnetConnectionMap(connection)
	case ConnectionProtocolVnc:
		return buildVncConnectionMap(connection)
	case ConnectionProtocolMariaDb:
		return buildMariaDbOracleDatabaseConnectionMap(connection, connection.MariaDb)
	case ConnectionProtocolOracle:
		return buildMariaDbOracleDatabaseConnectionMap(connection, connection.Oracle)
	default:
		return map[string]interface{}{
			"protocol": protocol,
		}
	}
}

func buildKubernetesConnectionMap(connection *CommonPamSettingsConnectionResourceModel) map[string]interface{} {
	k8s := connection.Kubernetes
	if k8s == nil {
		return map[string]interface{}{
			"protocol": connection.Protocol.ValueString(),
		}
	}

	connMap := map[string]interface{}{
		"protocol": connection.Protocol.ValueString(),
	}

	if !connection.ConnectionPort.IsNull() && !connection.ConnectionPort.IsUnknown() {
		connMap["port"] = fmt.Sprintf("%d", connection.ConnectionPort.ValueInt32())
	}

	if !connection.LaunchCredential.IsNull() && !connection.LaunchCredential.IsUnknown() {
		connMap["userRecords"] = []string{connection.LaunchCredential.ValueString()}
	}

	setOptionalBoolField(connMap, "allowSupplyUser", k8s.AllowSupplyUser)
	setOptionalBoolField(connMap, "recordingIncludeKeys", k8s.RecordingIncludeKeys)
	setOptionalBoolField(connMap, "useSSL", k8s.UseSSL)
	setOptionalBoolField(connMap, "ignoreCert", k8s.IgnoreCert)
	setOptionalBoolField(connMap, "readOnly", k8s.ReadOnly)
	setOptionalStringField(connMap, "caCert", k8s.CaCert)
	setOptionalStringField(connMap, "clientCert", k8s.ClientCert)
	setOptionalStringField(connMap, "clientKey", k8s.ClientKey)
	setOptionalStringField(connMap, "namespace", k8s.Namespace)
	setOptionalStringField(connMap, "pod", k8s.Pod)
	setOptionalStringField(connMap, "container", k8s.Container)
	setOptionalStringField(connMap, "command", k8s.Command)
	setOptionalStringField(connMap, "backspace", k8s.Backspace)
	setOptionalStringField(connMap, "colorScheme", k8s.ColorScheme)
	setOptionalStringField(connMap, "fontName", k8s.FontName)

	if !k8s.FontSize.IsNull() && !k8s.FontSize.IsUnknown() {
		connMap["fontSize"] = fmt.Sprintf("%d", k8s.FontSize.ValueInt32())
	}

	if !k8s.Scrollback.IsNull() && !k8s.Scrollback.IsUnknown() {
		connMap["scrollback"] = k8s.Scrollback.ValueInt32()
	}

	return connMap
}

func buildDatabaseConnectionMap(connection *CommonPamSettingsConnectionResourceModel, db *ConnectionDatabaseModel) map[string]interface{} {
	connMap := map[string]interface{}{
		"protocol": connection.Protocol.ValueString(),
	}

	if !connection.ConnectionPort.IsNull() && !connection.ConnectionPort.IsUnknown() {
		connMap["port"] = fmt.Sprintf("%d", connection.ConnectionPort.ValueInt32())
	}

	if !connection.LaunchCredential.IsNull() && !connection.LaunchCredential.IsUnknown() {
		connMap["userRecords"] = []string{connection.LaunchCredential.ValueString()}
	}

	if db == nil {
		return connMap
	}

	setOptionalBoolField(connMap, "allowSupplyUser", db.AllowSupplyUser)
	setOptionalBoolField(connMap, "recordingIncludeKeys", db.RecordingIncludeKeys)
	setOptionalBoolField(connMap, "readOnly", db.ReadOnly)
	setOptionalBoolField(connMap, "disableCopy", db.DisableCopy)
	setOptionalBoolField(connMap, "disablePaste", db.DisablePaste)
	setClipboardDataSizeLimitField(connMap, db.ClipboardDataSizeLimit)
	setOptionalBoolField(connMap, "disableCsvExport", db.DisableCsvExport)
	setOptionalBoolField(connMap, "disableCsvImport", db.DisableCsvImport)
	setOptionalStringField(connMap, "database", db.Database)
	setOptionalStringField(connMap, "colorScheme", db.ColorScheme)
	setOptionalStringField(connMap, "fontName", db.FontName)

	if !db.FontSize.IsNull() && !db.FontSize.IsUnknown() {
		connMap["fontSize"] = fmt.Sprintf("%d", db.FontSize.ValueInt32())
	}

	if !db.Scrollback.IsNull() && !db.Scrollback.IsUnknown() {
		connMap["scrollback"] = db.Scrollback.ValueInt32()
	}

	return connMap
}

// buildMariaDbOracleDatabaseConnectionMap is the shared payload builder for mariadb
// and oracle protocols. "allowSupplyUser" maps to the
// "Allow users to select credentials from their vault" toggle in the vault UI.
func buildMariaDbOracleDatabaseConnectionMap(connection *CommonPamSettingsConnectionResourceModel, db *ConnectionMariaDbOracleDatabaseModel) map[string]interface{} {
	connMap := map[string]interface{}{
		"protocol": connection.Protocol.ValueString(),
	}

	if !connection.ConnectionPort.IsNull() && !connection.ConnectionPort.IsUnknown() {
		connMap["port"] = fmt.Sprintf("%d", connection.ConnectionPort.ValueInt32())
	}

	if !connection.LaunchCredential.IsNull() && !connection.LaunchCredential.IsUnknown() {
		connMap["userRecords"] = []string{connection.LaunchCredential.ValueString()}
	}

	if db == nil {
		return connMap
	}

	setOptionalBoolField(connMap, "allowSupplyUser", db.AllowSupplyUser)
	setOptionalBoolField(connMap, "recordingIncludeKeys", db.RecordingIncludeKeys)
	setOptionalBoolField(connMap, "disableCopy", db.DisableCopy)
	setOptionalBoolField(connMap, "disablePaste", db.DisablePaste)
	setClipboardDataSizeLimitField(connMap, db.ClipboardDataSizeLimit)
	setOptionalBoolField(connMap, "disableCsvExport", db.DisableCsvExport)
	setOptionalBoolField(connMap, "disableCsvImport", db.DisableCsvImport)
	setOptionalStringField(connMap, "database", db.Database)

	return connMap
}

func buildRdpConnectionMap(connection *CommonPamSettingsConnectionResourceModel) map[string]interface{} {
	connMap := map[string]interface{}{
		"protocol": connection.Protocol.ValueString(),
	}

	if !connection.ConnectionPort.IsNull() && !connection.ConnectionPort.IsUnknown() {
		connMap["port"] = fmt.Sprintf("%d", connection.ConnectionPort.ValueInt32())
	}

	if !connection.LaunchCredential.IsNull() && !connection.LaunchCredential.IsUnknown() {
		connMap["userRecords"] = []string{connection.LaunchCredential.ValueString()}
	}

	rdp := connection.Rdp
	if rdp == nil {
		return connMap
	}

	setOptionalBoolField(connMap, "allowSupplyUser", rdp.AllowSupplyUser)
	setOptionalBoolField(connMap, "recordingIncludeKeys", rdp.RecordingIncludeKeys)
	setOptionalBoolField(connMap, "ignoreCert", rdp.IgnoreCert)
	setOptionalBoolField(connMap, "enableFullWindowDrag", rdp.EnableFullWindowDrag)
	setOptionalBoolField(connMap, "enableWallpaper", rdp.EnableWallpaper)
	setOptionalBoolField(connMap, "enableTheming", rdp.EnableTheming)
	setOptionalBoolField(connMap, "enableFontSmoothing", rdp.EnableFontSmoothing)
	setOptionalBoolField(connMap, "enableDesktopComposition", rdp.EnableDesktopComposition)
	setOptionalBoolField(connMap, "enableMenuAnimations", rdp.EnableMenuAnimations)
	setOptionalBoolField(connMap, "disableBitmapCaching", rdp.DisableBitmapCaching)
	setOptionalBoolField(connMap, "disableOffscreenCaching", rdp.DisableOffscreenCaching)
	setOptionalBoolField(connMap, "disableGlyphCaching", rdp.DisableGlyphCaching)
	setOptionalBoolField(connMap, "consoleAudio", rdp.ConsoleAudio)
	setOptionalBoolField(connMap, "disableAudio", rdp.DisableAudio)
	setOptionalBoolField(connMap, "enableAudioInput", rdp.EnableAudioInput)
	setOptionalBoolField(connMap, "enablePrinting", rdp.EnablePrinting)
	setOptionalBoolField(connMap, "forceLossless", rdp.ForceLossless)
	setOptionalBoolField(connMap, "readOnly", rdp.ReadOnly)
	setOptionalBoolField(connMap, "enableTouch", rdp.EnableTouch)
	setOptionalBoolField(connMap, "console", rdp.Console)
	setOptionalBoolField(connMap, "disableAuth", rdp.DisableAuth)
	setOptionalBoolField(connMap, "disableCopy", rdp.DisableCopy)
	setOptionalBoolField(connMap, "disablePaste", rdp.DisablePaste)
	setClipboardDataSizeLimitField(connMap, rdp.ClipboardDataSizeLimit)

	setOptionalStringField(connMap, "normalizeClipboard", rdp.NormalizeClipboard)
	setOptionalStringField(connMap, "security", rdp.Security)
	setOptionalStringField(connMap, "loadBalanceInfo", rdp.LoadBalanceInfo)
	setOptionalStringField(connMap, "preconnectionId", rdp.PreconnectionId)
	setOptionalStringField(connMap, "preconnectionBlob", rdp.PreconnectionBlob)
	setOptionalStringField(connMap, "redirectedPrinterName", rdp.RedirectedPrinterName)
	setOptionalStringField(connMap, "remoteApp", rdp.RemoteApp)
	setOptionalStringField(connMap, "remoteAppDir", rdp.RemoteAppDir)
	setOptionalStringField(connMap, "remoteAppArgs", rdp.RemoteAppArgs)
	setOptionalStringField(connMap, "timezone", rdp.Timezone)
	setOptionalStringField(connMap, "clientName", rdp.ClientName)
	setOptionalStringField(connMap, "initialProgram", rdp.InitialProgram)
	setOptionalStringField(connMap, "resizeMethod", rdp.ResizeMethod)
	setOptionalStringField(connMap, "serverLayout", rdp.ServerLayout)
	setOptionalStringField(connMap, "driveRedirectionPath", rdp.DriveRedirectionMode)

	setOptionalInt32Field(connMap, "colorDepth", rdp.ColorDepth)
	setOptionalInt32Field(connMap, "dpi", rdp.Dpi)
	setOptionalInt32Field(connMap, "height", rdp.Height)
	setOptionalInt32Field(connMap, "width", rdp.Width)

	if rdp.Sftp != nil {
		sftpMap := map[string]interface{}{}
		setOptionalBoolField(sftpMap, "enableSftp", rdp.Sftp.EnableSftp)
		setOptionalStringField(sftpMap, "sftpResourceUid", rdp.Sftp.SftpResourceUid)
		setOptionalStringField(sftpMap, "sftpUserUid", rdp.Sftp.SftpUserUid)
		setOptionalStringField(sftpMap, "sftpDirectory", rdp.Sftp.SftpDirectory)
		setOptionalInt32Field(sftpMap, "sftpServerAliveInterval", rdp.Sftp.SftpServerAliveInterval)
		connMap["sftp"] = sftpMap
	}

	return connMap
}

func buildSshConnectionMap(connection *CommonPamSettingsConnectionResourceModel) map[string]interface{} {
	connMap := map[string]interface{}{
		"protocol": connection.Protocol.ValueString(),
	}

	if !connection.ConnectionPort.IsNull() && !connection.ConnectionPort.IsUnknown() {
		connMap["port"] = fmt.Sprintf("%d", connection.ConnectionPort.ValueInt32())
	}

	if !connection.LaunchCredential.IsNull() && !connection.LaunchCredential.IsUnknown() {
		connMap["userRecords"] = []string{connection.LaunchCredential.ValueString()}
	}

	ssh := connection.Ssh
	if ssh == nil {
		return connMap
	}

	setOptionalBoolField(connMap, "allowSupplyUser", ssh.AllowSupplyUser)
	setOptionalBoolField(connMap, "recordingIncludeKeys", ssh.RecordingIncludeKeys)
	setOptionalBoolField(connMap, "readOnly", ssh.ReadOnly)
	setOptionalBoolField(connMap, "disableCopy", ssh.DisableCopy)
	setOptionalBoolField(connMap, "disablePaste", ssh.DisablePaste)
	setClipboardDataSizeLimitField(connMap, ssh.ClipboardDataSizeLimit)
	setOptionalStringField(connMap, "colorScheme", ssh.ColorScheme)
	setOptionalStringField(connMap, "fontName", ssh.FontName)
	setOptionalStringField(connMap, "hostKey", ssh.HostKey)
	setOptionalStringField(connMap, "command", ssh.Command)
	setOptionalStringField(connMap, "locale", ssh.Locale)
	setOptionalStringField(connMap, "timezone", ssh.Timezone)
	setOptionalStringField(connMap, "backspace", ssh.Backspace)
	setOptionalStringField(connMap, "terminalType", ssh.TerminalType)

	if !ssh.FontSize.IsNull() && !ssh.FontSize.IsUnknown() {
		connMap["fontSize"] = fmt.Sprintf("%d", ssh.FontSize.ValueInt32())
	}

	if !ssh.Scrollback.IsNull() && !ssh.Scrollback.IsUnknown() {
		connMap["scrollback"] = ssh.Scrollback.ValueInt32()
	}

	setOptionalInt32Field(connMap, "serverAliveInterval", ssh.ServerAliveInterval)

	if ssh.Sftp != nil {
		sftpMap := map[string]interface{}{}
		setOptionalBoolField(sftpMap, "enableSftp", ssh.Sftp.EnableSftp)
		connMap["sftp"] = sftpMap
	}

	return connMap
}

// extractSshConnectionFromResponse builds a ConnectionSshModel from the API response.
func extractSshConnectionFromResponse(sshConn *utils.SshConnectionResponse, pamEnabled *utils.PamSettingsEnabledResponse, dagDebug *utils.DagDebugResponse) *ConnectionSshModel {
	ssh := &ConnectionSshModel{}

	if pamEnabled != nil {
		ssh.SessionRecording = optionalBoolValue(pamEnabled.SessionRecording)
		ssh.TypescriptRecording = optionalBoolValue(pamEnabled.TypescriptRecording)
	} else {
		ssh.SessionRecording = types.BoolNull()
		ssh.TypescriptRecording = types.BoolNull()
	}

	if dagDebug != nil && dagDebug.VertexContent != nil {
		ssh.RotateOnTermination = optionalBoolValue(dagDebug.VertexContent.RotateOnTermination)
	} else {
		ssh.RotateOnTermination = types.BoolNull()
	}

	if sshConn == nil {
		return ssh
	}

	ssh.AllowSupplyUser = optionalBoolValue(sshConn.AllowSupplyUser)
	ssh.RecordingIncludeKeys = optionalBoolValue(sshConn.RecordingIncludeKeys)
	ssh.ReadOnly = optionalBoolValue(sshConn.ReadOnly)
	ssh.DisableCopy = optionalBoolValueWithDefault(sshConn.DisableCopy)
	ssh.DisablePaste = optionalBoolValueWithDefault(sshConn.DisablePaste)
	ssh.ClipboardDataSizeLimit = ClipboardDataSizeLimitFromBytes(sshConn.ClipboardBufferSize)
	ssh.ColorScheme = utils.StringOrNull(sshConn.ColorScheme)
	ssh.FontName = utils.StringOrNull(sshConn.FontName)
	ssh.FontSize = parseStringToInt32(sshConn.FontSize)
	if sshConn.Scrollback > 0 {
		ssh.Scrollback = types.Int32Value(int32(sshConn.Scrollback))
	} else {
		ssh.Scrollback = types.Int32Null()
	}
	ssh.HostKey = utils.StringOrNull(sshConn.HostKey)
	ssh.Command = utils.StringOrNull(sshConn.Command)
	ssh.Locale = utils.StringOrNull(sshConn.Locale)
	ssh.Timezone = utils.StringOrNull(sshConn.Timezone)
	if sshConn.ServerAliveInterval > 0 {
		ssh.ServerAliveInterval = types.Int32Value(int32(sshConn.ServerAliveInterval))
	} else {
		ssh.ServerAliveInterval = types.Int32Null()
	}
	ssh.Backspace = utils.StringOrNull(sshConn.Backspace)
	ssh.TerminalType = utils.StringOrNull(sshConn.TerminalType)

	if sshConn.Sftp != nil {
		ssh.Sftp = &ConnectionSshSftpModel{
			EnableSftp: optionalBoolValue(sshConn.Sftp.EnableSftp),
		}
	}

	return ssh
}

func buildTelnetConnectionMap(connection *CommonPamSettingsConnectionResourceModel) map[string]interface{} {
	connMap := map[string]interface{}{
		"protocol": connection.Protocol.ValueString(),
	}

	if !connection.ConnectionPort.IsNull() && !connection.ConnectionPort.IsUnknown() {
		connMap["port"] = fmt.Sprintf("%d", connection.ConnectionPort.ValueInt32())
	}

	if !connection.LaunchCredential.IsNull() && !connection.LaunchCredential.IsUnknown() {
		connMap["userRecords"] = []string{connection.LaunchCredential.ValueString()}
	}

	telnet := connection.Telnet
	if telnet == nil {
		return connMap
	}

	setOptionalBoolField(connMap, "allowSupplyUser", telnet.AllowSupplyUser)
	setOptionalBoolField(connMap, "recordingIncludeKeys", telnet.RecordingIncludeKeys)
	setOptionalBoolField(connMap, "readOnly", telnet.ReadOnly)
	setOptionalBoolField(connMap, "disableCopy", telnet.DisableCopy)
	setOptionalBoolField(connMap, "disablePaste", telnet.DisablePaste)
	setClipboardDataSizeLimitField(connMap, telnet.ClipboardDataSizeLimit)
	setOptionalStringField(connMap, "colorScheme", telnet.ColorScheme)
	setOptionalStringField(connMap, "fontName", telnet.FontName)
	setOptionalStringField(connMap, "usernameRegex", telnet.UsernameRegex)
	setOptionalStringField(connMap, "passwordRegex", telnet.PasswordRegex)
	setOptionalStringField(connMap, "loginSuccessRegex", telnet.LoginSuccessRegex)
	setOptionalStringField(connMap, "loginFailureRegex", telnet.LoginFailureRegex)
	setOptionalStringField(connMap, "backspace", telnet.Backspace)
	setOptionalStringField(connMap, "terminalType", telnet.TerminalType)

	if !telnet.FontSize.IsNull() && !telnet.FontSize.IsUnknown() {
		connMap["fontSize"] = fmt.Sprintf("%d", telnet.FontSize.ValueInt32())
	}

	if !telnet.Scrollback.IsNull() && !telnet.Scrollback.IsUnknown() {
		connMap["scrollback"] = telnet.Scrollback.ValueInt32()
	}

	return connMap
}

// extractTelnetConnectionFromResponse builds a ConnectionTelnetModel from the API response.
func extractTelnetConnectionFromResponse(telnetConn *utils.TelnetConnectionResponse, pamEnabled *utils.PamSettingsEnabledResponse, dagDebug *utils.DagDebugResponse) *ConnectionTelnetModel {
	telnet := &ConnectionTelnetModel{}

	if pamEnabled != nil {
		telnet.SessionRecording = optionalBoolValue(pamEnabled.SessionRecording)
		telnet.TypescriptRecording = optionalBoolValue(pamEnabled.TypescriptRecording)
	} else {
		telnet.SessionRecording = types.BoolNull()
		telnet.TypescriptRecording = types.BoolNull()
	}

	if dagDebug != nil && dagDebug.VertexContent != nil {
		telnet.RotateOnTermination = optionalBoolValue(dagDebug.VertexContent.RotateOnTermination)
	} else {
		telnet.RotateOnTermination = types.BoolNull()
	}

	if telnetConn == nil {
		return telnet
	}

	telnet.AllowSupplyUser = optionalBoolValue(telnetConn.AllowSupplyUser)
	telnet.RecordingIncludeKeys = optionalBoolValue(telnetConn.RecordingIncludeKeys)
	telnet.ReadOnly = optionalBoolValue(telnetConn.ReadOnly)
	telnet.DisableCopy = optionalBoolValueWithDefault(telnetConn.DisableCopy)
	telnet.DisablePaste = optionalBoolValueWithDefault(telnetConn.DisablePaste)
	telnet.ClipboardDataSizeLimit = ClipboardDataSizeLimitFromBytes(telnetConn.ClipboardBufferSize)
	telnet.ColorScheme = utils.StringOrNull(telnetConn.ColorScheme)
	telnet.FontName = utils.StringOrNull(telnetConn.FontName)
	telnet.FontSize = parseStringToInt32(telnetConn.FontSize)
	if telnetConn.Scrollback > 0 {
		telnet.Scrollback = types.Int32Value(int32(telnetConn.Scrollback))
	} else {
		telnet.Scrollback = types.Int32Null()
	}
	telnet.UsernameRegex = utils.StringOrNull(telnetConn.UsernameRegex)
	telnet.PasswordRegex = utils.StringOrNull(telnetConn.PasswordRegex)
	telnet.LoginSuccessRegex = utils.StringOrNull(telnetConn.LoginSuccessRegex)
	telnet.LoginFailureRegex = utils.StringOrNull(telnetConn.LoginFailureRegex)
	telnet.Backspace = utils.StringOrNull(telnetConn.Backspace)
	telnet.TerminalType = utils.StringOrNull(telnetConn.TerminalType)

	return telnet
}

func buildVncConnectionMap(connection *CommonPamSettingsConnectionResourceModel) map[string]interface{} {
	connMap := map[string]interface{}{
		"protocol": connection.Protocol.ValueString(),
	}

	if !connection.ConnectionPort.IsNull() && !connection.ConnectionPort.IsUnknown() {
		connMap["port"] = fmt.Sprintf("%d", connection.ConnectionPort.ValueInt32())
	}

	if !connection.LaunchCredential.IsNull() && !connection.LaunchCredential.IsUnknown() {
		connMap["userRecords"] = []string{connection.LaunchCredential.ValueString()}
	}

	vnc := connection.Vnc
	if vnc == nil {
		return connMap
	}

	setOptionalBoolField(connMap, "allowSupplyUser", vnc.AllowSupplyUser)
	setOptionalBoolField(connMap, "recordingIncludeKeys", vnc.RecordingIncludeKeys)
	setOptionalBoolField(connMap, "readOnly", vnc.ReadOnly)
	setOptionalBoolField(connMap, "disableCopy", vnc.DisableCopy)
	setOptionalBoolField(connMap, "disablePaste", vnc.DisablePaste)
	setClipboardDataSizeLimitField(connMap, vnc.ClipboardDataSizeLimit)
	setOptionalBoolField(connMap, "swapRedBlue", vnc.SwapRedBlue)
	setOptionalBoolField(connMap, "forceLossless", vnc.ForceLossless)
	setOptionalBoolField(connMap, "enableAudio", vnc.EnableAudio)
	setOptionalStringField(connMap, "audioServername", vnc.AudioServername)
	setOptionalStringField(connMap, "destHost", vnc.DestHost)
	setOptionalStringField(connMap, "clipboardEncoding", vnc.ClipboardEncoding)
	setOptionalStringField(connMap, "cursor", vnc.Cursor)

	if !vnc.DestPort.IsNull() && !vnc.DestPort.IsUnknown() {
		connMap["destPort"] = fmt.Sprintf("%d", vnc.DestPort.ValueInt32())
	}

	setOptionalInt32Field(connMap, "colorDepth", vnc.ColorDepth)

	if vnc.Sftp != nil {
		sftpMap := map[string]interface{}{}
		setOptionalBoolField(sftpMap, "enableSftp", vnc.Sftp.EnableSftp)
		setOptionalStringField(sftpMap, "sftpResourceUid", vnc.Sftp.SftpResourceUid)
		setOptionalStringField(sftpMap, "sftpUserUid", vnc.Sftp.SftpUserUid)
		setOptionalStringField(sftpMap, "sftpDirectory", vnc.Sftp.SftpDirectory)
		setOptionalInt32Field(sftpMap, "sftpServerAliveInterval", vnc.Sftp.SftpServerAliveInterval)
		connMap["sftp"] = sftpMap
	}

	return connMap
}

// extractVncConnectionFromResponse builds a ConnectionVncModel from the API response.
func extractVncConnectionFromResponse(vncConn *utils.VncConnectionResponse, pamEnabled *utils.PamSettingsEnabledResponse, existingVnc *ConnectionVncModel, dagDebug *utils.DagDebugResponse) *ConnectionVncModel {
	vnc := &ConnectionVncModel{}

	if pamEnabled != nil {
		vnc.SessionRecording = optionalBoolValue(pamEnabled.SessionRecording)
	} else {
		vnc.SessionRecording = types.BoolNull()
	}

	if dagDebug != nil && dagDebug.VertexContent != nil {
		vnc.RotateOnTermination = optionalBoolValue(dagDebug.VertexContent.RotateOnTermination)
	} else {
		vnc.RotateOnTermination = types.BoolNull()
	}

	if vncConn == nil {
		if existingVnc != nil {
			vnc.ColorDepth = existingVnc.ColorDepth
		}
		return vnc
	}

	vnc.AllowSupplyUser = optionalBoolValue(vncConn.AllowSupplyUser)
	vnc.RecordingIncludeKeys = optionalBoolValue(vncConn.RecordingIncludeKeys)
	vnc.ReadOnly = optionalBoolValue(vncConn.ReadOnly)
	vnc.DisableCopy = optionalBoolValueWithDefault(vncConn.DisableCopy)
	vnc.DisablePaste = optionalBoolValueWithDefault(vncConn.DisablePaste)
	vnc.ClipboardDataSizeLimit = ClipboardDataSizeLimitFromBytes(vncConn.ClipboardBufferSize)
	vnc.SwapRedBlue = optionalBoolValue(vncConn.SwapRedBlue)
	vnc.ForceLossless = optionalBoolValue(vncConn.ForceLossless)
	vnc.EnableAudio = optionalBoolValue(vncConn.EnableAudio)
	vnc.AudioServername = utils.StringOrNull(vncConn.AudioServername)
	vnc.DestHost = utils.StringOrNull(vncConn.DestHost)
	vnc.DestPort = parseStringToInt32(vncConn.DestPort)
	vnc.ClipboardEncoding = utils.StringOrNull(vncConn.ClipboardEncoding)
	vnc.Cursor = utils.StringOrNull(vncConn.Cursor)

	if strings.TrimSpace(vncConn.ColorDepth) != "" {
		vnc.ColorDepth = parseStringToInt32(vncConn.ColorDepth)
	} else if existingVnc != nil {
		vnc.ColorDepth = existingVnc.ColorDepth
	} else {
		vnc.ColorDepth = types.Int32Null()
	}

	if vncConn.Sftp != nil {
		vnc.Sftp = extractSftpFromResponse(vncConn.Sftp)
	}

	return vnc
}

func setOptionalInt32Field(m map[string]interface{}, key string, v types.Int32) {
	if !v.IsNull() && !v.IsUnknown() {
		m[key] = v.ValueInt32()
	}
}

func setOptionalBoolField(m map[string]interface{}, key string, v types.Bool) {
	if !v.IsNull() && !v.IsUnknown() {
		m[key] = v.ValueBool()
	}
}

func setOptionalStringField(m map[string]interface{}, key string, v types.String) {
	if !v.IsNull() && !v.IsUnknown() {
		m[key] = v.ValueString()
	}
}

// clipboardDataSizeLimitBytes maps the clipboard_data_size_limit enum values to the
// byte count Commander expects as connection.clipboardBufferSize.
var clipboardDataSizeLimitBytes = map[string]int{
	"256KB": 256 * 1024,
	"1MB":   1024 * 1024,
	"10MB":  10 * 1024 * 1024,
	"50MB":  50 * 1024 * 1024,
}

// setClipboardDataSizeLimitField sets connMap["clipboardBufferSize"] (bytes) from the
// clipboard_data_size_limit enum value.
func setClipboardDataSizeLimitField(m map[string]interface{}, v types.String) {
	if v.IsNull() || v.IsUnknown() {
		return
	}
	if bytes, ok := clipboardDataSizeLimitBytes[v.ValueString()]; ok {
		m["clipboardBufferSize"] = bytes
	}
}

// ClipboardDataSizeLimitFromBytes reverses setClipboardDataSizeLimitField, mapping
// connection.clipboardBufferSize back to its enum label. Returns null if bytes doesn't
// match one of the known sizes (e.g. not yet set).
func ClipboardDataSizeLimitFromBytes(bytes int) types.String {
	for label, b := range clipboardDataSizeLimitBytes {
		if b == bytes {
			return types.StringValue(label)
		}
	}
	return types.StringNull()
}

func BuildHostnameOrIPJSON(h *HostnameOrIPModel) string {
	m := map[string]string{
		"hostName": h.HostName.ValueString(),
	}
	if !h.AdministrativePort.IsNull() && !h.AdministrativePort.IsUnknown() {
		m["port"] = strconv.FormatInt(int64(h.AdministrativePort.ValueInt32()), 10)
	} else {
		m["port"] = ""
	}

	b, _ := json.Marshal(m)
	return string(b)
}

func AppendHostnameOrIPField(parts *[]string, h *HostnameOrIPModel) {
	if h == nil {
		return
	}
	hostnameJSON := BuildHostnameOrIPJSON(h)
	*parts = append(*parts, fmt.Sprintf("'%s=$JSON:%s'", FlagPamHostname, hostnameJSON))
}

func AppendOptionalTextField(parts *[]string, flag string, v types.String) {
	if v.IsNull() || v.IsUnknown() {
		return
	}
	*parts = append(*parts, fmt.Sprintf("'%s=%s'", flag, v.ValueString()))
}

func AppendChangedTextField(parts *[]string, flag string, plan, state types.String) {
	if plan.Equal(state) {
		return
	}
	if plan.IsUnknown() {
		return
	}
	if plan.IsNull() {
		*parts = append(*parts, fmt.Sprintf("'%s='", flag))
		return
	}
	*parts = append(*parts, fmt.Sprintf("'%s=%s'", flag, plan.ValueString()))
}

func AppendOptionalCheckboxField(parts *[]string, flag string, v types.Bool) {
	if v.IsNull() || v.IsUnknown() {
		return
	}
	*parts = append(*parts, fmt.Sprintf("'%s=%t'", flag, v.ValueBool()))
}

func AppendOptionalOnOffFlag(parts *[]string, flag string, v types.Bool) {
	if v.IsNull() || v.IsUnknown() {
		return
	}
	*parts = append(*parts, fmt.Sprintf("%s=%s", flag, boolToOnOff(v)))
}

func AppendChangedCheckboxField(parts *[]string, flag string, plan, state types.Bool) {
	if plan.Equal(state) {
		return
	}
	if plan.IsUnknown() {
		return
	}
	if plan.IsNull() {
		*parts = append(*parts, fmt.Sprintf("'%s='", flag))
		return
	}
	*parts = append(*parts, fmt.Sprintf("'%s=%t'", flag, plan.ValueBool()))
}

func HostnameOrIPEqual(a, b *HostnameOrIPModel) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.HostName.Equal(b.HostName) && a.AdministrativePort.Equal(b.AdministrativePort)
}
