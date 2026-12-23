# Backup, high availability and recovery

This page tells how dis-pgsql protects a DIS database server. It also tells what your team must do when a failure occurs.

The page applies when one team owns the server and its applications run in the same cluster as the `DatabaseServer`.

## What a server gets

| | `prod` server | `dev` server |
|---|---|---|
| High availability (HA) | Zone-redundant HA is on by default. | Azure does not support HA for this server size. |
| Point-in-time restore | 30 days | 14 days |
| Long-term backup | Planned: if the cluster has a backup vault, the vault keeps one copy each week for 12 months. The vault also keeps the copies in a second region. The platform team can use those copies only after Microsoft declares an outage of the region. If the cluster has no vault, there is no long-term backup. | There is no long-term backup. |
| Failover to a second region | There is no failover. | There is no failover. |
| Delete of the `DatabaseServer` | The Azure server and its data stay (`deletionPolicy: Retain`). | dis-pgsql deletes the Azure server and its data (`deletionPolicy: Delete`). |

You can change four settings on your server:

- Set `highAvailabilityEnabled: false` to remove HA from a `prod` server. HA doubles the cost of the server. Azure bills the standby at the same price as the primary.
- Set `backupRetentionDays` to change the point-in-time retention. The range is 7 to 35 days.
- Set `longTermBackupEnabled: false` to remove the long-term backup from a `prod` server. If the server already has a backup, the platform team must stop it in Azure.
- Set `deletionPolicy` to `Retain` or `Delete` to change what a delete of the `DatabaseServer` does with the Azure server.

The condition `LongTermBackupReady` on the `DatabaseServer` shows the state of the long-term backup. The reason `NoBackupVault` means that the cluster has no vault. If your server needs the long-term backup, ask the platform team for a vault.

## When a failure occurs

| Failure | What happens | Data loss | What your team does |
|---|---|---|---|
| A zone fails. The server has HA. | Azure moves to the standby in 60 to 120 seconds. | You lose no data. | Make sure that your application retries a failed connection. |
| A zone fails. The server has no HA. | The server stops until the zone returns. | You lose no data if the zone returns. | Wait. Planned: you can also ask the platform team to restore the server. |
| An application error or a bad migration writes wrong data. | Planned: the platform team restores the server or one database to a point in time before the error. | You lose all changes after that point in time. | Select the point in time. Stop the application before the restore. Start the application again after the restore. |
| Someone deletes the `DatabaseServer`. | With `deletionPolicy: Retain`, dis-pgsql keeps the Azure server and its data. `Retain` is the default for a `prod` server. With `Delete`, the default for all other servers, dis-pgsql deletes the Azure server. Azure keeps the backups of a deleted server for 5 days, but does not guarantee this. | With `Retain`, you lose no data. With `Delete`, you can lose all data. | With `Retain`, create the `DatabaseServer` again with the same namespace and the same name. dis-pgsql then continues on the Azure server that stayed. To delete a `prod` server, set `deletionPolicy: Delete` first, and then delete the `DatabaseServer`. |
| The region fails. | The server stops until the region returns. Planned: if Microsoft declares an outage of the region, the platform team creates a new server from the long-term backup. | Today, you lose all data if the region does not return. Planned: a server with a long-term backup loses a maximum of 7 days of changes. A server without one loses all data if the region does not return. | Restart the application with the new server. |

## Restore or move a server (planned)

A server restore and a move to a new region use the same steps:

1. dis-pgsql creates a new Azure server in addition to the old server, from a backup or a copy. Your `DatabaseServer` object does not change.
2. If the old server is available, dis-pgsql stops all writes on it.
3. For a move, dis-pgsql waits until the new server has all data from the old server.
4. dis-pgsql writes the new host to the connection ConfigMap.
5. Your team restarts the application. The application reads the new host.
6. dis-pgsql deletes the old server later, in a separate step.

For your application:

- The host changes. Read the host from the connection ConfigMap. Do not copy it into your own configuration.
- Your application cannot write from step 2 until it runs again after step 5.

A restore of one database on a server with more than one database is different. The platform team restores the data to a temporary server. Then it copies only that database to the original server. The host does not change. Your team stops only the applications of that database.

## What dis-pgsql does not do

- It does not move a server to a second region when the region fails.
- It does not keep the same host after a restore or a move.
- It does not stop or restart your applications.
- It does not let your team start a restore. Ask the platform team to do the restore.

## Servers with clients in other clusters

Some servers have clients in other clusters: the workflow-engine servers (one in each environment) and the central dis-console server. These clients do not read the connection ConfigMap. A new host needs a configuration change and a new release of the client. The private network links from those clusters must also stay correct. [Issue 4623](https://github.com/Altinn/altinn-platform/issues/4623) tracks the work for the workflow-engine servers.
