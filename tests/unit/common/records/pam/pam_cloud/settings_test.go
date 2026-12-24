// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamcloud_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/api"
	pamrecords "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/pam"
	commonpamcloud "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/pam/pam_cloud"
	"github.com/Keeper-Security/terraform-provider-commander/internal/provider/utils"
	"github.com/Keeper-Security/terraform-provider-commander/tests/helpers"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type (
	settings   = commonpamcloud.PamSettingsModel
	connection = commonpamcloud.PamConnectionModel
)

func nullConn() *connection {
	nb, ns := types.BoolNull(), types.SetNull(types.StringType)
	return &connection{
		RemoteBrowserIsolation: nb, ConnectionsRecording: nb, KeyEvents: nb, AllowUrlNavigation: nb, IgnoreServerCert: nb,
		AllowedUrls: ns, AllowedResourceUrls: ns, AutoFillTargets: ns, AutoFillCredentials: types.StringNull(),
		AllowCopy: nb, AllowPaste: nb, ClipboardDataSizeLimit: types.StringNull(), DisableAudio: nb,
		AudioChannels: types.Int32Null(), AudioBitDepth: types.Int64Null(), AudioSampleRate: types.Int64Null(),
		SessionPersistence: types.StringNull(), AllowFileUploads: nb, AllowFileDownloads: nb, AllowSupplyUser: nb,
		SuppressJsDialogs: nb, AcceptedLanguageCodes: types.StringNull(),
	}
}

func with(mut func(c *connection)) *settings {
	c := nullConn()
	if mut != nil {
		mut(c)
	}
	return &settings{Configuration: types.StringValue("cfg-uid"), Connection: c}
}

func set(values ...string) types.Set {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elems)
}

var (
	yes = types.BoolValue(true)
	no  = types.BoolValue(false)
)

const base = `pam rbi edit --record='rec-uid' --configuration='cfg-uid'`

func TestPamSettingsCommand(t *testing.T) {
	configOnly := &settings{Configuration: types.StringValue("cfg-uid")}
	cases := []struct {
		name        string
		plan, state *settings
		want        string
	}{
		{"create: only the configured settings are sent",
			with(func(c *connection) { c.RemoteBrowserIsolation, c.ConnectionsRecording, c.KeyEvents = yes, yes, yes }), nil,
			base + ` --remote-browser-isolation on --connections-recording on --key-events on`},
		{"create: unset booleans are not sent (no silent off)",
			with(func(c *connection) { c.KeyEvents = yes }), nil, base + ` --key-events on`},
		{"configuration only links the record", configOnly, nil, base},
		{"empty connection block links the record", with(nil), nil, base},
		{"unchanged: no command", with(func(c *connection) { c.KeyEvents = yes }), with(func(c *connection) { c.KeyEvents = yes }), ""},
		{"one setting changed",
			with(func(c *connection) { c.AllowCopy, c.AllowPaste = no, yes }),
			with(func(c *connection) { c.AllowCopy, c.AllowPaste = yes, yes }),
			base + ` --allow-copy off`},
		{"setting removed: default",
			with(nil), with(func(c *connection) { c.KeyEvents, c.AllowPaste = yes, no }),
			base + ` --key-events default --allow-paste default`},
		{"every boolean",
			with(func(c *connection) {
				c.RemoteBrowserIsolation, c.ConnectionsRecording, c.KeyEvents = yes, no, yes
				c.AllowUrlNavigation, c.IgnoreServerCert, c.AllowFileUploads, c.AllowFileDownloads = yes, no, yes, no
				c.AllowSupplyUser, c.AllowCopy, c.AllowPaste, c.DisableAudio = yes, no, yes, no
			}), nil,
			base + ` --remote-browser-isolation on --connections-recording off --key-events on --allow-url-navigation on` +
				` --ignore-server-cert off --allow-file-uploads on --allow-file-downloads off --allow-supply-user on` +
				` --allow-copy off --allow-paste on --disable-audio off`},
		{"lists, clipboard and persistence",
			with(func(c *connection) {
				c.AllowedUrls, c.AllowedResourceUrls = set("https://b.example.com/*", "https://a.example.com/*"), set("https://cdn.example.com/*")
				c.AutoFillTargets, c.AutoFillCredentials = set("#username", "#password"), types.StringValue("cred-uid")
				c.ClipboardDataSizeLimit, c.SessionPersistence = types.StringValue("10MB"), types.StringValue("user")
			}), nil,
			base + ` --allowed-urls='https://a.example.com/*' --allowed-urls='https://b.example.com/*'` +
				` --allowed-resource-urls='https://cdn.example.com/*' --autofill-targets='#password' --autofill-targets='#username'` +
				` --autofill-credentials='cred-uid' --clipboard-buffer-size 10mb --session-persistence user`},
		{"lists cleared",
			with(nil), with(func(c *connection) { c.AllowedUrls, c.AutoFillTargets = set("https://a.example.com/*"), set("#x") }),
			base + ` --allowed-urls='' --autofill-targets=''`},
		{"clipboard and persistence removed",
			with(nil), with(func(c *connection) {
				c.ClipboardDataSizeLimit, c.SessionPersistence = types.StringValue("1MB"), types.StringValue("user")
			}),
			base + ` --clipboard-buffer-size default --session-persistence default`},
		{"audio values are sent when set",
			with(func(c *connection) {
				c.AudioChannels, c.AudioBitDepth, c.AudioSampleRate = types.Int32Value(1), types.Int64Value(8), types.Int64Value(48000)
			}), nil,
			base + ` --audio-channels 1 --audio-bit-depth 8 --audio-sample-rate 48000`},
		{"audio values cannot be cleared: nothing is sent",
			with(nil), with(func(c *connection) { c.AudioChannels = types.Int32Value(2) }), ""},
		{"suppress js dialogs and accepted language codes are sent",
			with(func(c *connection) {
				c.SuppressJsDialogs, c.AcceptedLanguageCodes = yes, types.StringValue("en-US,en;q=0.9")
			}), nil,
			base + ` --suppress-js-dialogs on --accepted-language-codes='en-US,en;q=0.9'`},
		{"suppress js dialogs off",
			with(func(c *connection) { c.SuppressJsDialogs = no }), nil, base + ` --suppress-js-dialogs off`},
		{"suppress js dialogs and accepted language codes removed: default",
			with(nil), with(func(c *connection) {
				c.SuppressJsDialogs, c.AcceptedLanguageCodes = yes, types.StringValue("fr-FR")
			}),
			base + ` --suppress-js-dialogs default --accepted-language-codes='default'`},
		{"accepted language codes changed",
			with(func(c *connection) { c.AcceptedLanguageCodes = types.StringValue("de-DE") }),
			with(func(c *connection) { c.AcceptedLanguageCodes = types.StringValue("fr-FR") }),
			base + ` --accepted-language-codes='de-DE'`},
		{"configuration changed: relinks, sends the changes",
			&settings{Configuration: types.StringValue("cfg-2"), Connection: with(func(c *connection) { c.KeyEvents = yes }).Connection},
			with(func(c *connection) { c.KeyEvents = yes }),
			`pam rbi edit --record='rec-uid' --configuration='cfg-2'`},
		{"pam_settings removed, isolation was on: off", nil,
			with(func(c *connection) { c.RemoteBrowserIsolation = yes }),
			base + ` --remote-browser-isolation off`},
		{"pam_settings removed, isolation was off: nothing", nil, with(func(c *connection) { c.RemoteBrowserIsolation = no }), ""},
		{"neither set: nothing", nil, nil, ""},
	}
	for _, c := range cases {
		if got := commonpamcloud.PamSettingsCommand("rec-uid", c.plan, c.state); got != c.want {
			t.Errorf("%s:\n got  %q\n want %q", c.name, got, c.want)
		}
	}
}

func newApiManager(t *testing.T, url string, client *http.Client) *api.ApiManager {
	t.Helper()
	return &api.ApiManager{ServiceModeUrl: url, ServiceModeApiKey: "k", HttpClient: client, RetryMaxAttempts: 1}
}

func TestApplyPamSettings_SendsOneCommand(t *testing.T) {
	var commands []string
	mock := &helpers.CommandServer{}
	server := helpers.StartCommandServer(mock, func(cmd string, _ int) (string, interface{}) {
		commands = append(commands, cmd)
		return "", nil
	})
	defer server.Close()
	am := newApiManager(t, server.URL, server.Client())

	plan := with(func(c *connection) { c.RemoteBrowserIsolation, c.KeyEvents = yes, yes })
	if err := commonpamcloud.ApplyPamSettings(context.Background(), am, "rec-uid", plan, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var edits []string
	for _, c := range commands {
		if strings.HasPrefix(c, "pam rbi edit") {
			edits = append(edits, c)
		}
	}
	if len(edits) != 1 || edits[0] != base+` --remote-browser-isolation on --key-events on` {
		t.Errorf("expected one pam rbi edit, got %q", edits)
	}

	commands = nil
	if err := commonpamcloud.ApplyPamSettings(context.Background(), am, "rec-uid", plan, plan); err != nil || len(commands) != 0 {
		t.Errorf("unchanged settings must send nothing, got %v (err %v)", commands, err)
	}
}

// ---------------------------------------------------------------------------
// Read
// ---------------------------------------------------------------------------

// storedConnection is the pamRemoteBrowserSettings.connection of a cloud record
// after `pam rbi edit`, captured from Commander.
const storedConnection = `{"allowFileDownloads": false, "allowFileUploads": true, "allowSupplyUser": true, "allowUrlManipulation": true,
 "allowedResourceUrlPatterns": "https://cdn.example.com/*", "allowedUrlPatterns": "https://a.example.com/*\nhttps://b.example.com/*",
 "audioBps": 16, "audioChannels": 2, "audioSampleRate": 44100, "clipboardBufferSize": 1048576, "disableAudio": false,
 "disableCopy": true, "disablePaste": false, "ignoreInitialSslCert": true, "protocol": "http", "recordingIncludeKeys": true,
 "sessionPersistence": "user", "httpCredentialsUid": "cred-uid", "autofillConfiguration": "#username\n#password",
 "suppressJsDialogs": true, "acceptLanguage": "en-US,en;q=0.9"}`

func record(connectionJSON string) *utils.VaultRecordGetResponse {
	value := json.RawMessage(`[]`)
	if connectionJSON != "" {
		value = json.RawMessage(`[{"connection": ` + connectionJSON + `}]`)
	}
	return &utils.VaultRecordGetResponse{
		Type: "pamCloudResource",
		Fields: []utils.VaultRecordFieldResponse{
			{Type: "rbiUrl", Value: json.RawMessage(`["https://console.example.com"]`)},
			{Type: "accountNumber", Value: json.RawMessage(`["acct-1"]`)},
			{Type: "pamRemoteBrowserSettings", Value: value},
		},
	}
}

func read(rec *utils.VaultRecordGetResponse, existing *settings) *settings {
	var state commonpamcloud.PamCloudResourceModel
	state.PamSettings = existing
	commonpamcloud.MapVaultRecordGetResponseToPamCloudModel(rec, &state)
	return state.PamSettings
}

func eq(t *testing.T, name string, got, want attr.Value) {
	t.Helper()
	if !got.Equal(want) {
		t.Errorf("%s: got %v, want %v", name, got, want)
	}
}

func TestRead_Resource_MapsStoredSettings(t *testing.T) {
	existing := with(func(c *connection) {
		c.RemoteBrowserIsolation, c.ConnectionsRecording = yes, yes
		c.KeyEvents, c.AllowUrlNavigation, c.IgnoreServerCert, c.AllowFileUploads, c.AllowSupplyUser = yes, yes, yes, yes, yes
		c.AllowFileDownloads, c.AllowCopy, c.AllowPaste, c.DisableAudio = no, no, yes, no
		c.AllowedUrls, c.AllowedResourceUrls = set("https://a.example.com/*", "https://b.example.com/*"), set("https://cdn.example.com/*")
		c.AutoFillTargets, c.AutoFillCredentials = set("#username", "#password"), types.StringValue("cred-uid")
		c.ClipboardDataSizeLimit, c.SessionPersistence = types.StringValue("1MB"), types.StringValue("user")
		c.AudioChannels, c.AudioBitDepth, c.AudioSampleRate = types.Int32Value(2), types.Int64Value(16), types.Int64Value(44100)
		c.SuppressJsDialogs, c.AcceptedLanguageCodes = yes, types.StringValue("en-US,en;q=0.9")
	})
	got := read(record(storedConnection), existing)
	if got == nil || got.Connection == nil {
		t.Fatalf("expected pam_settings, got %+v", got)
	}
	c := got.Connection
	eq(t, "configuration kept from state", got.Configuration, types.StringValue("cfg-uid"))
	eq(t, "remote_browser_isolation kept (not readable)", c.RemoteBrowserIsolation, yes)
	eq(t, "connections_recording kept (not readable)", c.ConnectionsRecording, yes)
	eq(t, "key_events", c.KeyEvents, yes)
	eq(t, "allow_copy: disableCopy true -> false", c.AllowCopy, no)
	eq(t, "allow_paste", c.AllowPaste, yes)
	eq(t, "allowed_urls split on newlines", c.AllowedUrls, set("https://a.example.com/*", "https://b.example.com/*"))
	eq(t, "auto_fill_targets", c.AutoFillTargets, set("#username", "#password"))
	eq(t, "auto_fill_credentials", c.AutoFillCredentials, types.StringValue("cred-uid"))
	eq(t, "clipboard 1048576 bytes", c.ClipboardDataSizeLimit, types.StringValue("1MB"))
	eq(t, "session_persistence", c.SessionPersistence, types.StringValue("user"))
	eq(t, "audio_sample_rate", c.AudioSampleRate, types.Int64Value(44100))
	eq(t, "suppress_js_dialogs", c.SuppressJsDialogs, yes)
	eq(t, "accepted_language_codes", c.AcceptedLanguageCodes, types.StringValue("en-US,en;q=0.9"))
}

// Settings the configuration leaves unset must not appear as drift while
// Commander reports its defaults for them.
func TestRead_Resource_UnsetSettingsStayNull(t *testing.T) {
	existing := with(func(c *connection) { c.KeyEvents = yes })
	got := read(record(`{"protocol": "http", "recordingIncludeKeys": true}`), existing)
	c := got.Connection
	eq(t, "key_events read", c.KeyEvents, yes)
	for name, v := range map[string]attr.Value{
		"allow_copy": c.AllowCopy, "allow_paste": c.AllowPaste, "allow_url_navigation": c.AllowUrlNavigation,
		"ignore_server_cert": c.IgnoreServerCert, "allow_file_uploads": c.AllowFileUploads, "disable_audio": c.DisableAudio,
		"allow_supply_user": c.AllowSupplyUser, "allowed_urls": c.AllowedUrls, "auto_fill_targets": c.AutoFillTargets,
		"auto_fill_credentials": c.AutoFillCredentials, "clipboard_data_size_limit": c.ClipboardDataSizeLimit,
		"session_persistence": c.SessionPersistence, "audio_channels": c.AudioChannels,
		"suppress_js_dialogs": c.SuppressJsDialogs, "accepted_language_codes": c.AcceptedLanguageCodes,
	} {
		if !v.IsNull() {
			t.Errorf("%s: expected null (unset, Commander default), got %v", name, v)
		}
	}
}

// A value changed outside Terraform on a setting the configuration sets shows as drift.
func TestRead_Resource_DetectsDrift(t *testing.T) {
	existing := with(func(c *connection) { c.KeyEvents, c.AllowCopy = yes, yes })
	got := read(record(`{"protocol": "http", "recordingIncludeKeys": false, "disableCopy": true}`), existing)
	eq(t, "key_events drift true -> false", got.Connection.KeyEvents, no)
	eq(t, "allow_copy drift true -> false", got.Connection.AllowCopy, no)
}

func TestRead_Resource_EmptyFieldShowsConfiguredValuesAsDrift(t *testing.T) {
	existing := with(func(c *connection) { c.RemoteBrowserIsolation, c.KeyEvents = yes, yes })
	got := read(record(""), existing)
	eq(t, "key_events removed in the vault", got.Connection.KeyEvents, types.BoolNull())
	eq(t, "remote_browser_isolation still kept", got.Connection.RemoteBrowserIsolation, yes)
}

func TestRead_Resource_NoPamSettingsInStateStaysNil(t *testing.T) {
	if got := read(record(storedConnection), nil); got != nil {
		t.Errorf("a record configured elsewhere must not add pam_settings to state, got %+v", got)
	}
	configOnly := &settings{Configuration: types.StringValue("cfg-uid")}
	if got := read(record(storedConnection), configOnly); got.Connection != nil {
		t.Errorf("a missing connection block must stay missing, got %+v", got.Connection)
	}
}

func TestRead_DataSource(t *testing.T) {
	got := commonpamcloud.PamSettingsFromRecord(context.Background(), record(storedConnection))
	if got == nil || got.Connection == nil {
		t.Fatalf("expected settings, got %+v", got)
	}
	eq(t, "configuration unknown -> null", got.Configuration, types.StringNull())
	eq(t, "remote_browser_isolation unknown -> null", got.Connection.RemoteBrowserIsolation, types.BoolNull())
	eq(t, "connections_recording unknown -> null", got.Connection.ConnectionsRecording, types.BoolNull())
	eq(t, "key_events", got.Connection.KeyEvents, yes)
	eq(t, "allow_copy reported as stored", got.Connection.AllowCopy, no)
	eq(t, "allowed_urls", got.Connection.AllowedUrls, set("https://a.example.com/*", "https://b.example.com/*"))

	if got := commonpamcloud.PamSettingsFromRecord(context.Background(), record("")); got != nil {
		t.Errorf("empty field: expected nil, got %+v", got)
	}
	sparse := commonpamcloud.PamSettingsFromRecord(context.Background(), record(`{"protocol": "http"}`))
	eq(t, "empty list reported as null", sparse.Connection.AllowedUrls, types.SetNull(types.StringType))
}

func TestSchema_NoHiddenDefaults(t *testing.T) {
	block := commonpamcloud.PamSettingsBlock()
	conn, ok := block.Blocks["connection"].(schema.SingleNestedBlock)
	if !ok {
		t.Fatal("expected a connection block")
	}
	for _, name := range []string{"audio_channels", "audio_bit_depth", "audio_sample_rate", "session_persistence"} {
		a, ok := conn.Attributes[name]
		if !ok {
			t.Fatalf("%s missing", name)
		}
		if a.IsComputed() {
			t.Errorf("%s must not be computed: an unset value is not sent to Commander", name)
		}
	}
	for _, name := range []string{"configuration", "workflow"} {
		if _, ok := conn.Attributes[name]; ok {
			t.Errorf("connection must not have %s", name)
		}
	}
	if _, ok := block.Attributes["configuration"]; !ok {
		t.Error("pam_settings must have configuration")
	}
}

// ---------------------------------------------------------------------------
// JIT
// ---------------------------------------------------------------------------

func jit(mut func(j *pamrecords.CommonPamSettingsJitResourceModel)) *pamrecords.CommonPamSettingsJitResourceModel {
	j := &pamrecords.CommonPamSettingsJitResourceModel{
		CreateEphemeral: types.BoolNull(), Elevate: types.BoolNull(), ElevationMethod: types.StringNull(),
		ElevationString: types.StringNull(), BaseDistinguishedName: types.StringNull(),
		EphemeralAccountType: types.StringNull(), PamDirectoryRecord: types.StringNull(),
	}
	if mut != nil {
		mut(j)
	}
	return j
}

func withJit(cfg string, j *pamrecords.CommonPamSettingsJitResourceModel) *settings {
	s := with(nil)
	s.Configuration = types.StringValue(cfg)
	s.Jit = j
	return s
}

func elevateGroup(j *pamrecords.CommonPamSettingsJitResourceModel) {
	j.Elevate, j.ElevationMethod, j.ElevationString = yes, types.StringValue("group"), types.StringValue("wheel")
}

// applyCommands runs ApplyPamSettings against a mock Service Mode and returns
// the commands it sent, in order.
func applyCommands(t *testing.T, plan, state *settings) []string {
	t.Helper()
	var commands []string
	server := helpers.StartCommandServer(&helpers.CommandServer{}, func(cmd string, _ int) (string, interface{}) {
		commands = append(commands, cmd)
		return "", nil
	})
	defer server.Close()
	am := newApiManager(t, server.URL, server.Client())
	if err := commonpamcloud.ApplyPamSettings(context.Background(), am, "rec-uid", plan, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return commands
}

func TestApplyPamSettings_Jit(t *testing.T) {
	const link = `pam rbi edit --record='rec-uid' --configuration='cfg-uid'`
	const jitBase = `pam connection jit 'rec-uid' --configuration='cfg-uid'`
	const jitSet = jitBase + ` --elevate true --elevation-method='group' --elevation-string='wheel'`
	withElevation := jit(elevateGroup)

	cases := []struct {
		name        string
		plan, state *settings
		want        []string
	}{
		{"create: links the record, then sets JIT", withJit("cfg-uid", withElevation), nil, []string{link, jitSet}},
		{"create without jit: only the link", withJit("cfg-uid", nil), nil, []string{link}},
		{"unchanged: nothing", withJit("cfg-uid", withElevation), withJit("cfg-uid", withElevation), nil},
		{"jit changed: only JIT is sent",
			withJit("cfg-uid", jit(func(j *pamrecords.CommonPamSettingsJitResourceModel) {
				elevateGroup(j)
				j.ElevationString = types.StringValue("admins")
			})),
			withJit("cfg-uid", withElevation),
			[]string{jitBase + ` --elevate true --elevation-method='group' --elevation-string='admins'`}},
		{"value cleared: remove, then set what is left",
			withJit("cfg-uid", jit(func(j *pamrecords.CommonPamSettingsJitResourceModel) { j.Elevate = yes })),
			withJit("cfg-uid", withElevation),
			[]string{jitBase + ` --remove`, jitBase + ` --elevate true`}},
		{"jit block removed", withJit("cfg-uid", nil), withJit("cfg-uid", withElevation), []string{jitBase + ` --remove`}},
		{"jit block with no values is a removed block",
			withJit("cfg-uid", jit(nil)), withJit("cfg-uid", withElevation), []string{jitBase + ` --remove`}},
		{"pam_settings removed: JIT removed from the old link", nil, withJit("cfg-uid", withElevation), []string{jitBase + ` --remove`}},
		{"configuration changed: relink, then set JIT again",
			withJit("cfg-2", withElevation), withJit("cfg-uid", withElevation),
			[]string{`pam rbi edit --record='rec-uid' --configuration='cfg-2'`,
				`pam connection jit 'rec-uid' --configuration='cfg-2' --elevate true --elevation-method='group' --elevation-string='wheel'`}},
		{"domain account type sends the directory",
			withJit("cfg-uid", jit(func(j *pamrecords.CommonPamSettingsJitResourceModel) {
				j.CreateEphemeral, j.EphemeralAccountType, j.PamDirectoryRecord = yes, types.StringValue("domain"), types.StringValue("dir-uid")
			})), nil,
			[]string{link, jitBase + ` --create-ephemeral true --ephemeral-account-type='domain' --pam-directory-record='dir-uid'`}},
	}
	for _, c := range cases {
		got := applyCommands(t, c.plan, c.state)
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s:\n got  %q\n want %q", c.name, got, c.want)
		}
	}
}

// The data source cannot read the configuration of a cloud record, so the JIT
// read leaves --configuration out and Commander uses the record's only link.
func TestReadJitSettings_NoConfiguration(t *testing.T) {
	var commands []string
	server := helpers.StartCommandServer(&helpers.CommandServer{}, func(cmd string, _ int) (string, interface{}) {
		commands = append(commands, cmd)
		return "No JIT settings configured.", nil
	})
	defer server.Close()
	am := newApiManager(t, server.URL, server.Client())

	got, err := pamrecords.ReadJitSettings(context.Background(), am, "rec-uid", "")
	if err != nil || got != nil {
		t.Fatalf("expected no settings, got %+v (err %v)", got, err)
	}
	if len(commands) != 1 || commands[0] != `pam connection jit 'rec-uid' --show` {
		t.Errorf("unexpected command %q", commands)
	}
}

func TestIsNotLinkedError(t *testing.T) {
	err := errors.New("Record is not set up for connections. Use: pam connection edit ...")
	if !pamrecords.IsNotLinkedError(err) || pamrecords.IsNotLinkedError(errors.New("boom")) || pamrecords.IsNotLinkedError(nil) {
		t.Error("IsNotLinkedError mismatch")
	}
}

// The resource keeps the JIT settings from state when it maps the record; the
// resource read refreshes them separately.
func TestRead_Resource_KeepsJit(t *testing.T) {
	existing := withJit("cfg-uid", jit(elevateGroup))
	got := read(record(storedConnection), existing)
	if got == nil || got.Jit == nil || !got.Jit.Elevate.Equal(yes) {
		t.Errorf("jit must be carried over from state, got %+v", got)
	}
}

func TestSchema_Jit(t *testing.T) {
	block := commonpamcloud.PamSettingsBlock()
	j, ok := block.Blocks["jit"].(schema.SingleNestedBlock)
	if !ok {
		t.Fatal("expected a jit block")
	}
	for _, name := range []string{"create_ephemeral", "elevate", "elevation_method", "elevation_string",
		"base_distinguished_name", "ephemeral_account_type", "pam_directory_record"} {
		if _, ok := j.Attributes[name]; !ok {
			t.Errorf("jit.%s missing", name)
		}
	}
	if len(j.Validators) == 0 {
		t.Error("jit must validate the domain directory rule")
	}
	if _, ok := commonpamcloud.PamSettingsDataSourceAttribute().Attributes["jit"]; !ok {
		t.Error("data source pam_settings must expose jit")
	}
}

// ---------------------------------------------------------------------------
// url
// ---------------------------------------------------------------------------

func TestSchema_URLIsRequired(t *testing.T) {
	a, ok := commonpamcloud.SharedAttributes()["url"].(schema.StringAttribute)
	if !ok || !a.IsRequired() {
		t.Fatalf("url must be a required string attribute, got %+v", a)
	}
}

func TestURLValidator(t *testing.T) {
	cases := map[string]bool{
		"https://console.aws.amazon.com":        true,
		"http://10.0.0.5:8443/login":            true,
		"HTTPS://Console.Example.com/path?a=b":  true,
		"https://login.microsoftonline.com/x/y": true,
		"console.aws.amazon.com":                false,
		"ftp://example.com":                     false,
		"https://":                              false,
		"https:///path":                         false,
		"://example.com":                        false,
		"https://exa mple.com":                  false,
		" https://example.com":                  false,
		"javascript:alert(1)":                   false,
	}
	for value, ok := range cases {
		var resp validator.StringResponse
		commonpamcloud.URLValidator().ValidateString(context.Background(),
			validator.StringRequest{Path: path.Root("url"), ConfigValue: types.StringValue(value)}, &resp)
		if got := !resp.Diagnostics.HasError(); got != ok {
			t.Errorf("%q: valid = %v, want %v", value, got, ok)
		}
	}
	// Null and unknown are left to the framework (required) and to later plans.
	for _, v := range []types.String{types.StringNull(), types.StringUnknown()} {
		var resp validator.StringResponse
		commonpamcloud.URLValidator().ValidateString(context.Background(),
			validator.StringRequest{Path: path.Root("url"), ConfigValue: v}, &resp)
		if resp.Diagnostics.HasError() {
			t.Errorf("%v must not be an error", v)
		}
	}
}

// ---------------------------------------------------------------------------
// KeeperAI
// ---------------------------------------------------------------------------

func aiEnabled(v bool) *pamrecords.CommonPamSettingsAiResourceModel {
	return &pamrecords.CommonPamSettingsAiResourceModel{Enabled: types.BoolValue(v)}
}

func withAi(cfg string, ai *pamrecords.CommonPamSettingsAiResourceModel) *settings {
	s := with(nil)
	s.Configuration = types.StringValue(cfg)
	s.Ai = ai
	return s
}

func TestApplyPamSettings_Ai(t *testing.T) {
	const link = `pam rbi edit --record='rec-uid' --configuration='cfg-uid'`
	const aiBase = `pam connection ai 'rec-uid' --configuration='cfg-uid'`
	const jitBase = `pam connection jit 'rec-uid' --configuration='cfg-uid'`

	critical := &pamrecords.CommonPamSettingsAiResourceModel{
		Enabled:  types.BoolValue(true),
		Critical: &pamrecords.PamSettingsAiRiskLevelModel{TerminateSession: yes},
	}
	const criticalCmd = aiBase + ` --enabled on --unset='critical' --unset='high' --unset='medium' --unset='low' --set='critical.terminate=true'`

	cases := []struct {
		name        string
		plan, state *settings
		want        []string
	}{
		{"create: link, then KeeperAI", withAi("cfg-uid", aiEnabled(true)), nil, []string{link, aiBase + ` --enabled on`}},
		{"create with risk levels", withAi("cfg-uid", critical), nil, []string{link, criticalCmd}},
		{"create without keeper_ai: only the link", withAi("cfg-uid", nil), nil, []string{link}},
		{"unchanged: nothing", withAi("cfg-uid", aiEnabled(true)), withAi("cfg-uid", aiEnabled(true)), nil},
		{"enabled changed", withAi("cfg-uid", aiEnabled(false)), withAi("cfg-uid", aiEnabled(true)), []string{aiBase + ` --enabled off`}},
		{"enabled removed: default", withAi("cfg-uid", &pamrecords.CommonPamSettingsAiResourceModel{}), withAi("cfg-uid", aiEnabled(true)),
			[]string{aiBase + ` --enabled default`}},
		{"pam_settings removed: settings removed from the old link", nil, withAi("cfg-uid", critical),
			[]string{aiBase + ` --remove`, aiBase + ` --enabled default`}},
		{"configuration changed: relink, then KeeperAI again",
			withAi("cfg-2", critical), withAi("cfg-uid", critical),
			[]string{`pam rbi edit --record='rec-uid' --configuration='cfg-2'`,
				`pam connection ai 'rec-uid' --configuration='cfg-2' --enabled on --unset='critical' --unset='high' --unset='medium' --unset='low' --set='critical.terminate=true'`}},
	}
	for _, c := range cases {
		got := applyCommands(t, c.plan, c.state)
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s:\n got  %q\n want %q", c.name, got, c.want)
		}
	}

	// JIT is written before KeeperAI.
	both := withAi("cfg-uid", aiEnabled(true))
	both.Jit = jit(elevateGroup)
	got := applyCommands(t, both, nil)
	want := []string{link,
		jitBase + ` --elevate true --elevation-method='group' --elevation-string='wheel'`,
		aiBase + ` --enabled on`}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("jit and keeper_ai order:\n got  %q\n want %q", got, want)
	}
}

// The data source cannot read the configuration of a cloud record: the
// KeeperAI read leaves --configuration out and Commander uses the only link.
func TestReadAiSettings_NoConfiguration(t *testing.T) {
	var commands []string
	server := helpers.StartCommandServer(&helpers.CommandServer{}, func(cmd string, _ int) (string, interface{}) {
		commands = append(commands, cmd)
		return "", []string{"KeeperAI Settings for X (rec-uid):", "AI Threat Detection: on", "AI Session Terminate on Detection: default", "No risk-level KeeperAI settings configured."}
	})
	defer server.Close()
	am := newApiManager(t, server.URL, server.Client())

	got, err := pamrecords.ReadAiSettings(context.Background(), am, "rec-uid", "")
	if err != nil || got == nil || !got.Enabled.Equal(yes) {
		t.Fatalf("expected enabled settings, got %+v (err %v)", got, err)
	}
	if len(commands) != 1 || commands[0] != `pam connection ai 'rec-uid' --show` {
		t.Errorf("unexpected command %q", commands)
	}
}

func TestRead_Resource_KeepsAi(t *testing.T) {
	existing := withAi("cfg-uid", aiEnabled(true))
	got := read(record(storedConnection), existing)
	if got == nil || got.Ai == nil || !got.Ai.Enabled.Equal(yes) {
		t.Errorf("keeper_ai must be carried over from state, got %+v", got)
	}
}

func TestSchema_Ai(t *testing.T) {
	block := commonpamcloud.PamSettingsBlock()
	ai, ok := block.Blocks["keeper_ai"].(schema.SingleNestedBlock)
	if !ok {
		t.Fatal("expected a keeper_ai block")
	}
	if _, ok := ai.Attributes["enabled"]; !ok {
		t.Error("keeper_ai.enabled missing")
	}
	if _, ok := ai.Attributes["session_terminate"]; ok {
		t.Error("keeper_ai.session_terminate was removed")
	}
	for _, level := range []string{"critical", "high", "medium", "low"} {
		if _, ok := ai.Blocks[level]; !ok {
			t.Errorf("keeper_ai.%s missing", level)
		}
	}
	if _, ok := commonpamcloud.PamSettingsDataSourceAttribute().Attributes["keeper_ai"]; !ok {
		t.Error("data source pam_settings must expose keeper_ai")
	}
}

func TestKeeperAiRequiresRecordingValidator(t *testing.T) {
	aiType := map[string]attr.Type{"enabled": types.BoolType}
	connType := map[string]attr.Type{"remote_browser_isolation": types.BoolType, "connections_recording": types.BoolType}
	objType := map[string]attr.Type{"keeper_ai": types.ObjectType{AttrTypes: aiType}, "connection": types.ObjectType{AttrTypes: connType}}

	build := func(enabled types.Bool, conn *[2]types.Bool) types.Object {
		ai := types.ObjectValueMust(aiType, map[string]attr.Value{"enabled": enabled})
		c := types.ObjectNull(connType)
		if conn != nil {
			c = types.ObjectValueMust(connType, map[string]attr.Value{"remote_browser_isolation": conn[0], "connections_recording": conn[1]})
		}
		return types.ObjectValueMust(objType, map[string]attr.Value{"keeper_ai": ai, "connection": c})
	}
	cases := []struct {
		name    string
		enabled types.Bool
		conn    *[2]types.Bool
		valid   bool
	}{
		{"recorded", yes, &[2]types.Bool{yes, yes}, true},
		{"not recorded", yes, &[2]types.Bool{yes, no}, false},
		{"recording unset", yes, &[2]types.Bool{yes, types.BoolNull()}, false},
		{"isolation off", yes, &[2]types.Bool{no, yes}, false},
		{"no connection block", yes, nil, false},
		{"disabled needs nothing", no, nil, true},
		{"enabled unset needs nothing", types.BoolNull(), nil, true},
		{"unknown recording is skipped", yes, &[2]types.Bool{yes, types.BoolUnknown()}, true},
	}
	for _, c := range cases {
		var resp validator.ObjectResponse
		commonpamcloud.KeeperAiRequiresRecordingValidator().ValidateObject(context.Background(),
			validator.ObjectRequest{Path: path.Root("pam_settings"), ConfigValue: build(c.enabled, c.conn)}, &resp)
		if got := !resp.Diagnostics.HasError(); got != c.valid {
			t.Errorf("%s: valid = %v, want %v", c.name, got, c.valid)
		}
	}
}

// ---------------------------------------------------------------------------
// Workflow
// ---------------------------------------------------------------------------

// workflowRead mirrors `pam workflow read --format json` through Service Mode
// for a workflow with 1 approval needed, a 2 hour duration and one user approver.
func workflowRead() map[string]interface{} {
	return map[string]interface{}{
		"record_uid": "rec-uid",
		"parameters": map[string]interface{}{
			"approvals_needed": 1, "checkout_needed": true, "start_access_on_approval": false,
			"require_reason": true, "require_ticket": false, "require_mfa": false,
			"access_duration": "2 hours",
			"allowed_times":   map[string]interface{}{"allowed_days": []string{"Monday"}, "time_ranges": []string{"09:00-17:00"}, "timezone": "Etc/UTC"},
		},
		"approvers": []map[string]interface{}{{"escalation": false, "type": "user", "email": "a@example.com"}},
	}
}

func cloudWorkflow() *pamrecords.PamCloudWorkflowModel {
	return &pamrecords.PamCloudWorkflowModel{
		CheckoutNeeded: yes, RequireMfa: no,
		AccessDuration: types.StringValue("2h"), AllowedDays: set("mon"),
		TimeRange: types.StringValue("09:00-17:00"), Timezone: types.StringUnknown(),
		RequestApproval: &pamrecords.PamWorkflowRequestApprovalModel{
			ApprovalsNeeded: types.Int32Value(1), RequireReason: yes, RequireTicket: no,
			Approvers: []pamrecords.PamWorkflowApproverModel{{
				User: types.StringValue("a@example.com"), Team: types.StringNull(), Escalation: types.BoolNull(), EscalationAfter: types.StringNull(),
			}},
		},
	}
}

func withWorkflow(w *pamrecords.PamCloudWorkflowModel) *settings {
	s := with(nil) // configuration cfg-uid
	s.Workflow = w
	return s
}

// applyWorkflowCommands runs ApplyPamSettings against a mock that has a stored
// workflow when stored is true, and returns the commands sent, reads excluded.
func applyWorkflowCommands(t *testing.T, plan, state *settings, stored bool) []string {
	t.Helper()
	var commands []string
	server := helpers.StartCommandServer(&helpers.CommandServer{}, func(cmd string, _ int) (string, interface{}) {
		if strings.HasPrefix(cmd, "pam workflow read") {
			if stored {
				return "", workflowRead()
			}
			return "", map[string]interface{}{"status": "no_workflow"}
		}
		commands = append(commands, cmd)
		return "", nil
	})
	defer server.Close()
	am := newApiManager(t, server.URL, server.Client())
	if err := commonpamcloud.ApplyPamSettings(context.Background(), am, "rec-uid", plan, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return commands
}

func TestApplyPamSettings_Workflow(t *testing.T) {
	const link = `pam rbi edit --record='rec-uid' --configuration='cfg-uid'`

	// Create: link, then the workflow (created with 0 approvals, approver added, count set).
	plan := withWorkflow(cloudWorkflow())
	got := applyWorkflowCommands(t, plan, nil, true)
	if len(got) < 4 || got[0] != link ||
		!strings.HasPrefix(got[1], `pam workflow create 'rec-uid' --approvals-needed 0`) ||
		got[2] != `pam workflow add-approver 'rec-uid' --user='a@example.com' --format json` ||
		got[len(got)-1] != `pam workflow update 'rec-uid' --approvals-needed 1 --format json` {
		t.Errorf("create sequence unexpected: %q", got)
	}
	// What Commander stored fills in the computed time zone, and the configured spelling is kept.
	if !plan.Workflow.Timezone.Equal(types.StringValue("Etc/UTC")) || !plan.Workflow.AccessDuration.Equal(types.StringValue("2h")) {
		t.Errorf("plan not updated from the read: timezone %v, duration %v", plan.Workflow.Timezone, plan.Workflow.AccessDuration)
	}

	// Unchanged: nothing is sent, and the stored time zone carries over.
	state := withWorkflow(cloudWorkflow())
	state.Workflow.Timezone = types.StringValue("Etc/UTC")
	unchanged := withWorkflow(cloudWorkflow())
	if got := applyWorkflowCommands(t, unchanged, state, true); len(got) != 0 {
		t.Errorf("unchanged workflow must send nothing, got %q", got)
	}
	if !unchanged.Workflow.Timezone.Equal(types.StringValue("Etc/UTC")) {
		t.Errorf("time zone must come from state, got %v", unchanged.Workflow.Timezone)
	}

	// pam_settings removed: the workflow is deleted.
	if got := applyWorkflowCommands(t, nil, state, true); len(got) != 1 || got[0] != `pam workflow delete 'rec-uid' --format json` {
		t.Errorf("removing pam_settings must delete the workflow, got %q", got)
	}
	// workflow block removed: deleted too.
	if got := applyWorkflowCommands(t, withWorkflow(nil), state, true); len(got) != 1 || got[0] != `pam workflow delete 'rec-uid' --format json` {
		t.Errorf("removing the workflow block must delete it, got %q", got)
	}
	// Without a workflow block nothing about workflows is sent.
	if got := applyWorkflowCommands(t, withWorkflow(nil), nil, false); len(got) != 1 || got[0] != link {
		t.Errorf("only the link expected, got %q", got)
	}
}

func TestRead_Resource_KeepsWorkflow(t *testing.T) {
	existing := withWorkflow(cloudWorkflow())
	if got := read(record(storedConnection), existing); got == nil || got.Workflow == nil {
		t.Errorf("workflow must be carried over from state, got %+v", got)
	}
}

func TestSchema_Workflow(t *testing.T) {
	wfBlock, ok := commonpamcloud.PamSettingsBlock().Blocks["workflow"].(schema.SingleNestedBlock)
	if !ok {
		t.Fatal("expected a workflow block")
	}
	for _, name := range []string{"checkout_needed", "require_mfa", "access_duration", "allowed_days", "time_range", "timezone"} {
		if _, ok := wfBlock.Attributes[name]; !ok {
			t.Errorf("workflow.%s missing", name)
		}
	}
	if _, ok := wfBlock.Attributes["request_approval"]; !ok {
		if _, ok := wfBlock.Blocks["request_approval"]; !ok {
			t.Error("workflow.request_approval missing")
		}
	}
	if _, ok := commonpamcloud.PamSettingsDataSourceAttribute().Attributes["workflow"]; !ok {
		t.Error("data source pam_settings must expose workflow")
	}
}
