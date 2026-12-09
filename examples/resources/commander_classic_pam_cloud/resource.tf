# ------------------------------------------------------------------
# Example 1 - Minimal: only required fields (title)
# ------------------------------------------------------------------
resource "commander_classic_pam_cloud" "minimal" {
  title = "PAM Cloud - aws-prod"
}

# ------------------------------------------------------------------
# Example 2 - All cloud fields + share permissions
# ------------------------------------------------------------------
resource "commander_classic_pam_cloud" "full_fields" {
  title              = "PAM Cloud - aws-prod"
  url                = "https://console.aws.amazon.com"
  account_identifier = "123456789012"
  notes              = "Production AWS account."
  folder_location    = "_REPLACE_WITH_SHARED_FOLDER_UID_"

  # ----------------------------------------------------------------
  # PAM settings (optional), applied with `pam rbi edit`, so the connection
  # block takes the same settings as a pam_remote_browser record. Needs a
  # Commander build where pam rbi edit supports pamCloudResource. Commander
  # cannot return configuration, remote_browser_isolation or
  # connections_recording for cloud records; those are kept from state.
  # ----------------------------------------------------------------
  pam_settings {
    configuration = "_REPLACE_WITH_PAM_CONFIGURATION_UID_"

    connection {
      remote_browser_isolation = true
      connections_recording    = true
      key_events               = true

      allow_url_navigation = true
      allowed_urls         = ["https://console.aws.amazon.com/*"]

      allow_copy                = true
      allow_paste               = false
      clipboard_data_size_limit = "10MB"
    }
  }

  # ----------------------------------------------------------------
  # Per-user share permissions (optional).
  # Map key = user email. Each value is { can_share, can_edit }.
  # Both flags default to false (view-only).
  # Omit the block entirely to skip share reconciliation.
  # ----------------------------------------------------------------
  share = {
    "alice@example.com" = {
      can_share = true
      can_edit  = true
    }
    "bob@example.com" = {
      can_edit = true
    }
  }
}
