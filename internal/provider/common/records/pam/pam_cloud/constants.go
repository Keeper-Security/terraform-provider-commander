// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamcloud

const (
	IDDescription         = "The PAM cloud record UID assigned by Keeper after create."
	IDMarkdownDescription = "The PAM cloud record **UID** assigned by Keeper after create."

	TitleDescription         = "Title of the PAM cloud record."
	TitleMarkdownDescription = "**Title** of the PAM cloud record."

	FolderDescription         = "Folder UID or path to store PAM cloud record in your Keeper vault. If not provided, the record will be stored in the root path of vault."
	FolderMarkdownDescription = "Folder **UID** or path to store PAM cloud record in your Keeper vault. If not provided, the record will be stored in the root path of vault."

	URLDescription         = "URL of the cloud resource, an absolute http:// or https:// URL such as https://console.aws.amazon.com."
	URLMarkdownDescription = "**URL** of the cloud resource, an absolute `http://` or `https://` URL such as `https://console.aws.amazon.com`."

	AccountIdentifierDescription         = "Account identifier of the cloud resource."
	AccountIdentifierMarkdownDescription = "**Account identifier** of the cloud resource."

	NotesDescription         = "Notes for this PAM cloud record."
	NotesMarkdownDescription = "**Notes** for this PAM cloud record."
)

// Vault field types of the pamCloudResource record type, as returned by
// `get <uid> --format json`.
const (
	FieldTypeURL               = "rbiUrl"
	FieldTypeAccountIdentifier = "accountNumber"
)

const (
	PamSettingsDescription         = "PAM settings for the PAM cloud record, applied with pam rbi edit. The connection settings are the same as pam_remote_browser_settings on a remote browser record. Requires a Commander build where pam rbi edit supports pamCloudResource (Commander pull request #2621). Commander cannot return configuration, remote_browser_isolation or connections_recording for cloud records, so changes to them made outside Terraform are not detected; every other setting is read back."
	PamSettingsMarkdownDescription = "PAM settings for the PAM cloud record, applied with `pam rbi edit`. The connection settings are the same as `pam_remote_browser_settings` on a remote browser record. Requires a Commander build where `pam rbi edit` supports `pamCloudResource` (Commander pull request #2621). Commander cannot return `configuration`, `remote_browser_isolation` or `connections_recording` for cloud records, so changes to them made outside Terraform are not detected; every other setting is read back."

	PamSettingsDataSourceDescription         = "PAM settings of the PAM cloud record. configuration, connection.remote_browser_isolation and connection.connections_recording cannot be read from Commander for cloud records and are always null."
	PamSettingsDataSourceMarkdownDescription = "PAM settings of the PAM cloud record. `configuration`, `connection.remote_browser_isolation` and `connection.connections_recording` cannot be read from Commander for cloud records and are always null."

	PamSettingsConfigurationDescription         = "PAM configuration UID the cloud record is linked to. Required when pam_settings is set."
	PamSettingsConfigurationMarkdownDescription = "PAM configuration **UID** the cloud record is linked to. Required when `pam_settings` is set."

	PamSettingsConnectionDescription         = "Connection settings for the PAM cloud record. Only the settings you set are sent to Commander; a setting you remove is reset to its default."
	PamSettingsConnectionMarkdownDescription = "**Connection** settings for the PAM cloud record. Only the settings you set are sent to Commander; a setting you remove is reset to its default."
)

const (
	ConnectionSuppressJsDialogsDescription         = "Suppress JavaScript dialogs (alert, confirm and prompt boxes) in remote browser sessions. Needs a Commander build whose pam rbi edit supports --suppress-js-dialogs."
	ConnectionSuppressJsDialogsMarkdownDescription = "**Suppress JavaScript dialogs** (alert, confirm and prompt boxes) in remote browser sessions. Needs a Commander build whose `pam rbi edit` supports `--suppress-js-dialogs`."

	ConnectionAcceptedLanguageCodesDescription         = "Accepted language codes, sent as the HTTP Accept-Language value of the remote browser, for example en-US,en;q=0.9. Needs a Commander build whose pam rbi edit supports --accepted-language-codes."
	ConnectionAcceptedLanguageCodesMarkdownDescription = "**Accepted language codes**, sent as the HTTP `Accept-Language` value of the remote browser, for example `en-US,en;q=0.9`. Needs a Commander build whose `pam rbi edit` supports `--accepted-language-codes`."
)

// pam rbi edit flags for the connection settings only cloud records expose.
const (
	FlagSuppressJsDialogs     = "--suppress-js-dialogs"
	FlagAcceptedLanguageCodes = "--accepted-language-codes"
)

// Commander CLI record field flags for pamCloudResource record type.
const (
	FlagURL               = "f.rbiUrl"
	FlagAccountIdentifier = "f.accountNumber"
)
