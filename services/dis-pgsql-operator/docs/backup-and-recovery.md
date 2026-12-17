# Backup, high availability and recovery

This page tells how dis-pgsql protects a DIS DB server. It also tells what your team must do when a failure occurs.

The page applies when one team owns the server and its applications run in the same cluster as the `DatabaseServer`.

## What a server gets

| | `prod` server | `dev` server |
|---|---|---|
| High availability (HA) | Zone-redundant HA is on by default. | Azure does not support HA for this server size. |
| Point-in-time restore | 30 days | 14 days |
| Long-term backup | Planned: one copy each week. Each copy stays in a second region for 12 months. | None |
| Failover to a second region | No | No |

You can change two settings on your server:

- Set `highAvailabilityEnabled: false` to remove HA from a `prod` server. HA doubles the cost of the server. Azure bills the standby at the same price as the primary.
- Set `backupRetentionDays` to change the point-in-time retention. The range is 7 to 35 days.

## When a failure occurs

| Failure | What happens | Data loss | What your team does |
|---|---|---|---|
| A zone fails. The server has HA. | Azure moves to the standby in 60 to 120 seconds. | None. | No action is necessary. The application connects again. |
| A zone fails. The server has no HA. | The server stops until the zone returns. | None, if the zone returns. | Wait, or ask the platform team to restore the server. |
| An application error or a bad migration writes wrong data. | The platform team restores the server or one database to a point in time before the error. | You lose all changes after that point in time. | Select the point in time. Stop the application before the restore. Start the application again after the restore. |
| Someone deletes the `DatabaseServer`. | Today, dis-pgsql deletes the Azure server. Azure keeps the backups for 5 days, but does not guarantee this. Planned: dis-pgsql keeps the Azure server. | Today, you can lose all data. | Do not delete a `DatabaseServer` that has data that you need. |
| The region fails. | The server stops until the region returns. Planned: if the region does not return, the platform team creates a new server from the long-term backup. | You can lose a maximum of 7 days of changes. | Restart the application with the new server. |

## Restore or move a server (planned)

A server restore, a change of the server size family and a move to a new region use the same steps:

1. dis-pgsql creates a new Azure server next to the old server, from a backup or a copy. Your `DatabaseServer` object does not change.
2. dis-pgsql stops all writes on the old server.
3. dis-pgsql writes the new host to the connection ConfigMap.
4. Your team restarts the application. The application reads the new host.
5. dis-pgsql deletes the old server later, in a separate step.

For your application:

- The host changes. Read the host from the connection ConfigMap. Do not copy it into your own configuration.
- Your application cannot write from step 2 until it runs again after step 4.

A restore of one database on a server with more than one database is different. The platform team restores the data to a temporary server. Then it copies only that database to the original server. The host does not change. Only the application of that database stops.

## What dis-pgsql does not do

- It does not fail over to a second region.
- It does not keep the same host after a restore or a move.
- It does not stop or restart your applications.
- It does not let your team start a restore. Ask the platform team to do the restore.

## Servers with clients in other clusters

Two servers have clients in other clusters: the workflow-engine server and the central dis-console server. These clients do not read the connection ConfigMap. A new host needs a configuration change and a new release of the client. The private network links from those clusters must also stay correct. [Issue 4623](https://github.com/Altinn/altinn-platform/issues/4623) has the rules for the workflow-engine server.
