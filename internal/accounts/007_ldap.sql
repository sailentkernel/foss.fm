ALTER TABLE accounts ADD COLUMN ldap_id BLOB;
CREATE UNIQUE INDEX accounts_ldap_id ON accounts(ldap_id) WHERE ldap_id IS NOT NULL;

PRAGMA user_version = 7;
