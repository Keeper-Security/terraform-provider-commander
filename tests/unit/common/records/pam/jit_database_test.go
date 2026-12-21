// Copyright Keeper Security, Inc. 2026
// SPDX-License-Identifier: MPL-2.0

package pamrecords_test

import (
	"testing"

	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"

	commonpamrecords "github.com/Keeper-Security/terraform-provider-commander/internal/provider/common/records/pam"
)

func jitBlockAttributes(t *testing.T, block schema.SingleNestedBlock) map[string]schema.Attribute {
	t.Helper()
	jit, ok := block.Blocks["jit"].(schema.SingleNestedBlock)
	if !ok {
		t.Fatal("pam_settings has no jit block")
	}
	return jit.Attributes
}

// PAM Database records do not offer ephemeral_account_type or
// pam_directory_record in the jit block; PAM Machine and Directory records do.
func TestDatabaseJitSchemaOmitsEphemeralAccountType(t *testing.T) {
	removed := []string{"ephemeral_account_type", "pam_directory_record"}
	kept := []string{"create_ephemeral", "elevate", "elevation_method", "elevation_string", "elevation_expiry", "base_distinguished_name"}

	database := jitBlockAttributes(t, commonpamrecords.CommonPamDatabaseSettingsBlock(commonpamrecords.DatabaseProtocols))
	machine := jitBlockAttributes(t, commonpamrecords.CommonPamSettingsBlock(commonpamrecords.MachineDirectoryProtocols))

	for _, name := range removed {
		if _, ok := database[name]; ok {
			t.Errorf("database jit block still has %s", name)
		}
		if _, ok := machine[name]; !ok {
			t.Errorf("machine jit block lost %s", name)
		}
	}
	for _, name := range kept {
		if _, ok := database[name]; !ok {
			t.Errorf("database jit block is missing %s", name)
		}
	}

	ds := commonpamrecords.CommonPamDatabaseSettingsDataSourceAttribute(commonpamrecords.DatabaseProtocols)
	jitDS, ok := ds.Attributes["jit"].(dschema.SingleNestedAttribute)
	if !ok {
		t.Fatal("database data source has no jit attribute")
	}
	for _, name := range removed {
		if _, ok := jitDS.Attributes[name]; ok {
			t.Errorf("database data source jit still has %s", name)
		}
	}
}
