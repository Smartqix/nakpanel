-- Executed only over the private, isolated hosting socket.
DO $$
BEGIN
 IF current_user <> 'nphostpg' OR current_setting('cluster_name') <> 'nakpanel-hosting' OR current_setting('port') <> '5447'
 OR current_setting('data_directory') <> '/var/lib/nakpanel-hostpg/data'
 OR current_setting('unix_socket_directories') <> '/run/nakpanel-hostpg' OR current_setting('listen_addresses') <> '127.0.0.1'
 OR inet_server_addr() IS NOT NULL THEN RAISE EXCEPTION 'wrong PostgreSQL instance'; END IF;
END $$;
BEGIN;
REVOKE ALL ON DATABASE postgres FROM PUBLIC;
REVOKE ALL ON DATABASE template0 FROM PUBLIC;
REVOKE ALL ON DATABASE template1 FROM PUBLIC;
REVOKE ALL ON SCHEMA public FROM PUBLIC;
CREATE TABLE public.nakpanel_hosted_databases (
 database_id bigint PRIMARY KEY CHECK (database_id>0),
 name text NOT NULL,
 principal text NOT NULL,
 status text NOT NULL CHECK(status IN ('pending','active','removing','removed'))
);
CREATE UNIQUE INDEX hosted_database_names ON public.nakpanel_hosted_databases(name) WHERE status!='removed';
CREATE UNIQUE INDEX hosted_database_principals ON public.nakpanel_hosted_databases(principal) WHERE status!='removed';
COMMIT;
