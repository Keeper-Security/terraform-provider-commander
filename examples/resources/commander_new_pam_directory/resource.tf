# ------------------------------------------------------------------
# Example 1 - Minimal: Active Directory with only required fields
# ------------------------------------------------------------------
resource "commander_new_pam_directory" "minimal" {
  title = "PAM Directory - corp-dc-01"

  hostname_or_ip = {
    hostname            = "dc-01.corp.example.com"
    administrative_port = 636
  }
}

# ------------------------------------------------------------------
# Example 2 - Active Directory with all directory fields + share
# ------------------------------------------------------------------
resource "commander_new_pam_directory" "active_directory" {
  title = "PAM Directory - corp-dc-01"

  hostname_or_ip = {
    hostname            = "dc-01.corp.example.com"
    administrative_port = 636
  }

  use_ssl        = true
  domain_name    = "corp.example.com"
  directory_type = "active_directory" # active_directory | openldap

  alternative_ips = [
    "10.0.1.10",
    "10.0.1.11",
  ]

  directory_id    = "d-926724afcc"
  user_match      = "OU=ServiceAccounts,DC=corp,DC=example,DC=com"
  provider_group  = "Azure"
  provider_region = "us-east-1"
  notes           = "Primary domain controller for corp.example.com"
  folder_location = "_REPLACE_WITH_NSF_FOLDER_UID_"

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

# ------------------------------------------------------------------
# Example 3 - OpenLDAP directory
# ------------------------------------------------------------------
resource "commander_new_pam_directory" "openldap" {
  title = "PAM Directory - ldap-server"

  hostname_or_ip = {
    hostname            = "ldap.internal.example.com"
    administrative_port = 389
  }

  use_ssl        = false
  domain_name    = "internal.example.com"
  directory_type = "openldap"
  user_match     = "/ou=People/"
  notes          = "Internal OpenLDAP server for user discovery."
}

# ------------------------------------------------------------------
# Example 4 - Full configuration with PAM settings (SSH connection)
# ------------------------------------------------------------------
resource "commander_new_pam_directory" "full" {
  title = "PAM Directory - prod-dc"

  hostname_or_ip = {
    hostname            = "prod-dc.corp.example.com"
    administrative_port = 636
  }

  use_ssl        = true
  domain_name    = "corp.example.com"
  directory_type = "active_directory"

  alternative_ips = [
    "10.0.2.10",
    "10.0.2.11",
    "10.0.2.12",
  ]

  directory_id    = "d-926724afcc"
  user_match      = "OU=Users,DC=corp,DC=example,DC=com"
  provider_group  = "AWS"
  provider_region = "us-west-2"
  notes           = "Production domain controller with full PAM settings."
  folder_location = "_REPLACE_WITH_NSF_FOLDER_UID_"

  pam_settings {
    configuration              = "_REPLACE_WITH_PAM_CONFIGURATION_UID_"
    administrative_credentials = "_REPLACE_WITH_ADMIN_CREDENTIAL_UID_"
    allow_supply_host          = false

    tunnel {
      enable                   = true
      remote_target_port       = 636
      re_use_port              = true
      use_specified_local_port = true
      local_port               = 10636
    }

    # Just-In-Time (JIT) access (optional). Applied with `pam connection jit`.
    jit {
      create_ephemeral       = true    # create an ephemeral account for each session
      ephemeral_account_type = "linux" # linux | mac | windows | domain
      elevate                = true
      elevation_method       = "group" # group | role
      elevation_string       = "sudo"  # group or role to elevate to
      elevation_expiry       = "1h"    # 5m to 365d, e.g. 30m, 2h, 1d12h30m; needs elevate = true

      # For domain accounts, set ephemeral_account_type = "domain" and the
      # pamDirectory (Active Directory or OpenLDAP) record UID:
      # pam_directory_record    = "_REPLACE_WITH_PAM_DIRECTORY_UID_"
      # base_distinguished_name = "OU=Users,DC=corp,DC=example" # only with domain
    }

    # Access request workflow (optional). Applied with `pam workflow`; needs the
    # "Can manage workflow settings" enforcement. Times use the time zone of the
    # host running Commander / Service Mode, reported in the read-only `timezone`.
    workflow {
      checkout_needed          = true
      start_access_on_approval = false
      require_mfa              = true
      access_duration          = "2h" # 1-99 followed by m | h | d (at most two digits)
      allowed_days             = ["mon", "tue", "wed", "thu", "fri"]
      time_range               = "09:00-17:00"

      request_approval {
        approvals_needed = 1
        require_reason   = true
        require_ticket   = false

        approvers = [
          { user = "approver@example.com" },
          # A team approver takes the team UID (22 characters), not the team name: a name
          # is rejected at plan time because Commander reports teams by UID. Find the UID
          # with `enterprise-team --list` or in the Admin Console.
          # Escalation approvers get requests after escalation_after.
          { team = "_REPLACE_WITH_TEAM_UID_", escalation = true, escalation_after = "30m" },
        ]
      }
    }

    # KeeperAI threat detection (optional). Applied with `pam connection ai`.
    keeper_ai {
      enabled = true

      critical {
        terminate_session = true

        policy_on_detection {
          monitor           = ["systemctl status"]
          terminate_session = ["rm -rf /", "shutdown"]
        }
      }
      high {
        terminate_session = true

        policy_on_detection {
          terminate_session = ["passwd"]
        }
      }
      # low supports only monitor tags (Commander stores low.terminate as false and has no low.deny).
      low {
        policy_on_detection {
          monitor = ["ls", "pwd"]
        }
      }
    }

    connection {
      enable            = true
      protocol          = "ssh"
      connection_port   = 22
      launch_credential = "_REPLACE_WITH_LAUNCH_CREDENTIAL_UID_"

      ssh {
        session_recording         = true
        typescript_recording      = true
        recording_include_keys    = true
        allow_supply_user         = false
        read_only                 = false
        color_scheme              = "black-white"
        font_name                 = "monospace"
        font_size                 = 12
        scrollback                = 2000
        backspace                 = "127"
        terminal_type             = "xterm-256color"
        locale                    = "en_US.UTF-8"
        timezone                  = "America/New_York"
        server_alive_interval     = 60
        command                   = "/bin/bash"
        disable_copy              = false
        disable_paste             = false
        clipboard_data_size_limit = "10MB" # 256KB | 1MB | 10MB | 50MB

        sftp {
          enable_sftp = true
        }
      }
    }
  }

  share = {
    "alice@example.com" = "full-manager"
    "bob@example.com"   = "content-manager"
  }
}

# ------------------------------------------------------------------
# Example 5 - PAM settings with tunnel only (no connection)
# ------------------------------------------------------------------
resource "commander_new_pam_directory" "tunnel_only" {
  title = "PAM Directory - tunnel-dc"

  hostname_or_ip = {
    hostname = "tunnel-dc.corp.example.com"
  }

  domain_name    = "corp.example.com"
  directory_type = "active_directory"

  pam_settings {
    configuration = "_REPLACE_WITH_PAM_CONFIGURATION_UID_"

    tunnel {
      enable             = true
      remote_target_port = 389
    }
  }
}
