# Prepare a website inventory

This operator tool converts a local, reviewed metadata export into the four columns accepted by **Tools & Settings → Migration**. It has no network client and performs no provisioning, data transfer, DNS changes or archive extraction. Keep the source and generated inventory in a private directory outside Git.

## Upload metadata in the panel

In **Tools & Settings → Migration**, select the provider, attach one reviewed XML or JSON file, leave CSV blank and choose **Check inventory**. The administrator-only upload uses the same parser as the CLI. The raw file stays in memory for this request. The draft contains only eligible domains and recognized configuration labels. The page shows excluded sites separately with the reason. Resolve these at the source before exporting again.

Replace every `review` value in the draft, or remove uncertain rows. Check the inventory again. The panel evaluates each destination against its loaded domains and PHP runtimes. Review the selected subscription before creating a website. A file preview never starts an import job or changes DNS. To keep source metadata off the panel, run the local CLI instead and submit only its reviewed CSV.

## Choose an export

Use plain UTF-8 files. Each batch accepts one provider and up to 100 websites, with a 4 MiB limit per input file. Supply only the fields described below. Exclude passwords, API credentials, usernames, paths, customer details and mail content. Use smaller batches for large inventories.

- **Plesk** accepts one XML response packet from [site/get](https://docs.plesk.com/en/developer-guide/remote-api-guide/about-xml-api/reference/managing-sites-domains/getting-information-about-sites/) or [webspace/get](https://docs.plesk.com/en/developer-guide/developing-extensions-for-plesk/plesk-features-available-for-extensions/communicate-with-plesk-api/xml-api/). Export primary subscriptions and additional sites separately. Keep each result’s successful status and the name, optional ASCII name, status and hosting type in `data/gen_info`. Prefer general information only. A full hosting export can include credentials. If supplying sanitized [virtual hosting properties](https://docs.plesk.com/en/developer-guide/remote-api-guide/about-xml-api/reference/managing-sites-domains/hosting/), keep only `php` and `php_handler_id`. The importer recognizes standard versioned Plesk handler IDs such as `plesk-php84-fpm`. Other handlers require review.
- **cPanel** accepts the JSON result of WHM API 1 [php_get_vhost_versions](https://api.docs.cpanel.net/specifications/whm.openapi/php/php-php_get_vhost_versions). Keep the successful metadata and the fields `vhost`, `version` and `is_suspended` in each `data.versions` entry. An EasyApache package such as `ea-php85` yields PHP 8.5. Inherited and custom names require review. Missing suspension status puts the site on hold.

Review DNS names in ASCII form. Failed result packets, malformed or duplicate names, XML directives, ambiguous fields and oversize batches fail before output. Review source files for sensitive data before conversion. The tool does not scan inputs for credentials.

## Review and export

Run from the project root. These examples use the included fictional fixtures.

```sh
umask 077
go run ./tools/migration -source plesk -input tools/migration/testdata/plesk.xml
go run ./tools/migration -source cpanel -input tools/migration/testdata/cpanel.json
```

The default output is a JSON report. A hold marks a domain that needs separate handling for suspension, forwarding or hosting status. A `review` field marks an unknown. Neither source reliably determines which database or mail service belongs to an application. No value defaults to a declaration of “none.”

Make a separate CSV file with one row per reviewed domain, without a header. Each row contains the source domain, reviewed PHP runtime or `static`, database type and mail service. Choose `mariadb`, `mysql`, `postgres` or `none` for databases, and `imap`, `external` or `none` for mail. Check the application before changing PHP. A MySQL or PostgreSQL source still needs a database compatibility assessment.

```sh
go run ./tools/migration -source plesk -input tools/migration/testdata/plesk.xml \
  -choices tools/migration/testdata/choices.csv -format csv
```

Paste the CSV into **Migration** and choose the matching provider. Unreviewed domains keep placeholders. Held domains cannot be overridden and have their runtime replaced by `review` in CSV. Nakpanel checks for existing domains and ready PHP runtimes before offering a new website form. Keep unresolved rows out of cutover. Review the target subscription, backups, application data, mail delivery and HTTPS before changing DNS.

## Verify

```sh
go test ./tools/migration ./internal/control/migration
go test ./internal/control/http ./internal/control/web -run Migration
```

Tests feed both providers’ output into Nakpanel’s actual migration preview. They use synthetic XML and JSON fixtures and require no customer records or source servers.
