ALTER TABLE server_settings ADD COLUMN ldap_access_checks INTEGER NOT NULL DEFAULT 1
    CHECK (ldap_access_checks IN (0, 1));
