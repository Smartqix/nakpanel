# Service plans and subscriptions

## Delete a plan

An administrator can delete a hosting plan when it has no subscriptions. A
reseller can delete an unused hosting plan owned by that reseller. This applies
to draft, active and retired plans, including the initial hosting plans.

Use **Delete** on the hosting-plan list or the plan detail page, then confirm.
The plan, its service presets and its revision history are removed together.
A successful deletion is recorded in the audit log.
During submission the Delete button is disabled. If the request fails, it is
enabled again so the operator can review the error before retrying.

Any linked subscription blocks deletion, including suspended or cancelled
subscriptions and subscriptions with locked or custom settings. The interface
shows **In use**. Move those subscriptions to another plan or remove
them before deleting the plan. Retirement remains available when a plan should
stop accepting new subscriptions while existing subscriptions keep using it.

The server rechecks ownership and relies on the subscription foreign key during
deletion, so a stale page or concurrent subscription assignment cannot bypass
the restriction. Individual revision edits and deletions remain forbidden while
their plan exists. No hosted files, mailboxes or databases are deleted by this
action.

The feature uses migration `20261028000062_unused_plan_deletion.sql`. It does not
change the supported Ubuntu 26.04 or PHP 8.3/8.4/8.5 runtime contract.

## Prices and currency

A plan can have a monthly price. Type it as a normal amount, such as `19` or
`19.50`. The price is shown with the plan. Nakpanel does not bill customers.

An administrator chooses one currency for every plan under
**Tools & Settings > Currency**. Changing it does not convert saved prices.
Prices are stored in hundredths in `plans.price_cents`, and the currency in
`settings.currency` (migration `20261224000115_currency.sql`).

## Add-ons

The add-on form on a subscription opens with its current add-ons selected.
Saving a form that removes one names what the subscription loses and asks for
confirmation first.

## Delete a subscription or a customer

An administrator can delete a subscription from its page, and a reseller can
delete one of their own customers' subscriptions. The page lists the websites,
databases, mailboxes and backups that go with it, and needs the name typed.
The websites, databases, mail domains, mailboxes, webmail addresses, DNS zones,
stored backups, FTP and SFTP logins, scheduled tasks and the system account are
erased from the server. Activity shows the progress. While that runs, the
subscription accepts no other change, and work on other subscriptions continues.
A subscription that a billing system manages is cancelled there instead.

The page refuses to start, and says why, while:

- the server itself uses the name of one of the websites, for example for the
  panel, mail or a nameserver;
- a website in the subscription is still being removed;
- DNSSEC is on for one of its domains, because the domain stops working until
  the DS record at the registrar is gone;
- another subscription uses one of its DNS zones or records.

If a step keeps failing, the deletion stops and the subscription page offers
**Continue deleting**. It starts again where it left off. Databases that exist on
the server under the same name but were not created by Nakpanel are left alone.
Incremental backup repositories belong to the server operator's own timer and
are not removed; see [Recovery](RECOVERY.md).

A customer can be deleted once they have no subscriptions. The contact details
and the panel sign-in go. The activity history stays.
