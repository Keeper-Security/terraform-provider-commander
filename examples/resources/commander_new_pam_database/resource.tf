# ------------------------------------------------------------------
# Example 1 - Minimal: only required fields (title + hostname)
# ------------------------------------------------------------------
resource "commander_new_pam_database" "minimal" {
  title = "PAM Database - mongo-prod"

  hostname_or_ip = {
    hostname = "mongo.internal.example.com"
  }
}

# ------------------------------------------------------------------
# Example 2 - All database fields + share permissions
# ------------------------------------------------------------------
# Supported database_type values:
#   postgresql, postgresql-flexible, mysql, mysql-flexible,
#   mariadb, mariadb-flexible, mssql, oracle, mongodb
resource "commander_new_pam_database" "full_fields" {
  title = "PAM Database - pg-prod"

  hostname_or_ip = {
    hostname            = "pg-prod.db.example.com"
    administrative_port = 5432
  }

  use_ssl         = true
  database_type   = "postgresql"
  database_id     = "db-926724afcc"
  provider_group  = "AWS"
  provider_region = "us-east-1"
  notes           = "Primary PostgreSQL database for production workloads."
  folder_location = "_REPLACE_WITH_NSF_FOLDER_UID_"

  # ----------------------------------------------------------------
  # Per-user share permissions (optional).
  # Map key = user email. Each value is one of:
  #   viewer, share-manager, content-manager,
  #   content-share-manager, full-manager.
  # Omit the block entirely to skip share reconciliation.
  # ----------------------------------------------------------------
  share = {
    "alice@example.com" = "full-manager"
    "bob@example.com"   = "content-manager"
    "carol@example.com" = "viewer"
  }
}

# ------------------------------------------------------------------
# Example 3 - Full PAM settings (tunnel + connection) + share
# ------------------------------------------------------------------
# Connection protocol on PAM Database records must be one of:
#   mysql, postgresql, sql-server
resource "commander_new_pam_database" "with_pam_settings" {
  title = "PAM Database - mysql-prod"

  hostname_or_ip = {
    hostname            = "mysql-prod.db.example.com"
    administrative_port = 3306
  }

  use_ssl         = true
  database_type   = "mysql"
  database_id     = "db-mysql-prod-01"
  provider_group  = "AWS"
  provider_region = "us-west-2"
  notes           = "Production MySQL cluster with Commander-managed sessions."
  folder_location = "_REPLACE_WITH_NSF_FOLDER_UID_"

  pam_settings {
    configuration              = "_REPLACE_WITH_PAM_CONFIGURATION_UID_"
    administrative_credentials = "_REPLACE_WITH_ADMIN_CREDENTIAL_UID_"
    allow_supply_host          = false

    tunnel {
      enable                   = true
      remote_target_port       = 3306
      re_use_port              = true
      use_specified_local_port = true
      local_port               = 33306
    }

    # Just-In-Time (JIT) access (optional). Applied with `pam connection jit`.
    jit {
      create_ephemeral        = true    # create an ephemeral account for each session
      ephemeral_account_type  = "linux" # linux | mac | windows | domain
      elevate                 = true
      elevation_method        = "group" # group | role
      elevation_string        = "sudo"  # group or role to elevate to
      elevation_expiry        = "1h"    # 5m to 365d, e.g. 30m, 2h, 1d12h30m; needs elevate = true
      base_distinguished_name = "OU=Users,DC=corp,DC=example"

      # For domain accounts, set ephemeral_account_type = "domain" and the
      # pamDirectory (Active Directory or OpenLDAP) record UID:
      # pam_directory_record = "_REPLACE_WITH_PAM_DIRECTORY_UID_"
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
      protocol          = "mysql"
      connection_port   = 3306
      launch_credential = "_REPLACE_WITH_LAUNCH_CREDENTIAL_UID_"

      mysql {
        session_recording         = true
        typescript_recording      = true
        recording_include_keys    = true
        allow_supply_user         = false
        read_only                 = false
        database                  = "app_production"
        disable_csv_export        = true
        disable_csv_import        = true
        disable_copy              = false
        disable_paste             = false
        clipboard_data_size_limit = "10MB" # 256KB | 1MB | 10MB | 50MB
        color_scheme              = "black-white"
        font_size                 = 12
      }
    }

    keeper_db {
      db_connection_method = "both" # both (default) | cli | keeperDB
      session_persistence  = "user" # none (default) | user | resource
    }
  }

  share = {
    "alice@example.com" = "full-manager"
    "bob@example.com"   = "viewer"
  }
}
