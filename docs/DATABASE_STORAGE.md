# Database storage and application setup

Open a website’s **Databases** tab. Choose an active MariaDB database and open **Connection details**. Switch the view to Laravel, WordPress or PHP to copy settings for that application. Replace the example password with the password saved when creating the database. Update the existing settings in place. Do not check secrets into Git.

The local MariaDB account uses the host's Unix socket. The examples apply to applications running on the hosting server. An external application cannot use this socket.

Choose **Storage and largest tables** for a read-only estimate of data and index allocation across all base tables. Up to eight tables appear in descending order. Views, backups, logs and export overhead are excluded. Refresh the figures by selecting this view again. For a full SQL export or import, open phpMyAdmin from the database row when available.

A request checks the signed-in user's dashboard scope, support context, customer and active subscription. The native agent must verify the database ownership marker and an unshared local principal. Missing evidence or a timeout leaves the storage view unavailable. Administrators should investigate ownership and grants before retrying. The panel never accepts database names or SQL for this inspection.

On a website with [hosted PostgreSQL](HOSTING_POSTGRESQL.md) enabled, choose PostgreSQL in the creation drawer. Connection details include port 5447 and local Laravel and PHP examples. The table view shows up to ten public tables or materialized views. Database backups and password resets are available in the website workspace.
