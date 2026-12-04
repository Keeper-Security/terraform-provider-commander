resource "commander_new_pam_remote_browser" "intranet_app" {
  title = "PAM RBI - intranet.example.com"
  url   = "https://intranet.example.com/app/login"

  notes           = "Internal HR portal; RBI + autofill + URL allow lists."
  folder_location = "_REPLACE_WITH_NSF_FOLDER_UID_" # NSF folder UID or path Commander accepts

  pam_remote_browser_settings = {
    # Required when this nested block is present - PAM configuration that owns RBI for this record.
    configuration = "_REPLACE_WITH_PAM_CONFIGURATION_UID_"

    # Access request workflow (optional). Applied with `pam workflow`; needs the
    # "Can manage workflow settings" enforcement. Times use the time zone of the
    # host running Commander / Service Mode, reported in the read-only `timezone`.
    workflow = {
      access_duration = "4h"
      allowed_days    = ["mon", "tue", "wed", "thu", "fri"]
      time_range      = "08:00-18:00"

      request_approval = {
        approvals_needed = 1
        require_reason   = true

        approvers = [{ user = "approver@example.com" }]
      }
    }

    remote_browser_isolation = true
    connections_recording    = true
    key_events               = true
    allow_url_navigation     = true
    ignore_server_cert       = true

    allowed_urls = toset([
      "localhost.com",
      "127.0.0.1:9000",
    ])

    allowed_resource_urls = toset([
      "localhost.com",
      "127.0.0.1:9000",
    ])

    auto_fill_credentials = "_REPLACE_WITH_CREDENTIALS_RECORD_UID_"
    auto_fill_targets = toset([
      "_REPLACE_WITH_AUTOFILL_TARGET_RECORD_UID_",
    ])
    allow_supply_user = true

    allow_copy                = true
    allow_paste               = true
    clipboard_data_size_limit = "1MB"
    disable_audio             = false

    audio_channels    = 2
    audio_bit_depth   = 16
    audio_sample_rate = 48000

    allow_file_uploads   = true
    allow_file_downloads = true

    session_persistence = "user"
  }

  # ----------------------------------------------------------------
  # Per-user share permissions (optional).
  # Map key = user email; value = one of:
  #   viewer, share-manager, content-manager,
  #   content-share-manager, full-manager.
  # ----------------------------------------------------------------
  share = {
    "alice@example.com" = "full-manager"
    "bob@example.com"   = "viewer"
  }
}
