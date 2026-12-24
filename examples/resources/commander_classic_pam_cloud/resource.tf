# ------------------------------------------------------------------
# Example 1 - Minimal: only required fields (title, url)
# ------------------------------------------------------------------
resource "commander_classic_pam_cloud" "minimal" {
  title = "PAM Cloud - aws-prod"
  url   = "https://console.aws.amazon.com" # required: absolute http:// or https:// URL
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
  # PAM settings (optional). The connection block takes the same settings as
  # a pam_remote_browser record and is applied with `pam rbi edit`; the jit
  # block is applied with `pam connection jit`. Needs a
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

      suppress_js_dialogs     = true             # suppress JavaScript alert/confirm/prompt dialogs
      accepted_language_codes = "en-US,en;q=0.9" # HTTP Accept-Language value
    }

    jit {
      elevate          = true
      elevation_method = "group" # group | role
      elevation_string = "_REPLACE_WITH_GROUP_OR_ROLE_"
      elevation_expiry = "1h" # 5m to 365d, one unit only (30m, 2h, 1d); needs elevate = true
    }

    # KeeperAI threat detection. Applied with `pam connection ai`. enabled = true
    # needs connection.remote_browser_isolation and connection.connections_recording
    # set to true: KeeperAI analyses recorded sessions.
    keeper_ai {
      enabled = true

      critical {
        terminate_session = true

        policy_on_detection {
          monitor           = ["systemctl status"]
          terminate_session = ["rm -rf /", "shutdown"]
        }
      }
    }

    # Access request workflow (optional). Applied with `pam workflow`; needs the
    # "Can manage workflow settings" enforcement. Times use the time zone of the
    # host running Commander / Service Mode, reported in the read-only `timezone`.
    workflow {
      checkout_needed = true
      require_mfa     = false
      access_duration = "2h" # 1-99 followed by m | h | d (at most two digits)
      allowed_days    = ["mon", "tue", "wed", "thu", "fri"]
      time_range      = "09:00-17:00"

      request_approval {
        approvals_needed = 1 # 0 needs no approval; more than 0 needs at least one approver
        require_reason   = true
        require_ticket   = false

        approvers = [
          { user = "approver@example.com" },

          # A team approver takes the team UID (22 characters), not the team name: a name
          # is rejected at plan time because Commander reports teams by UID. Find the UID
          # with `enterprise-info --teams`.
          # Escalation approvers get requests after escalation_after.
          # { team = "_REPLACE_WITH_TEAM_UID_", escalation = true, escalation_after = "30m" },
        ]
      }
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
