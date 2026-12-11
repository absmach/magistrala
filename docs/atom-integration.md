# Atom Integration Model

Magistrala uses **Atom** as the backend for identity, authorization, and the catalog.

Atom is the source of truth for:
- workspaces
- users
- devices
- channels
- groups
- roles
- access policies

Magistrala services such as rules, alarms, and reports remain Magistrala services, but they use Atom for identity and authorization.

Current Docker deployments use the Atom image configured by `ATOM_IMAGE` in `docker/.env`. For compatibility with the current Magistrala integration, the generated `MG_ATOM_TOKEN_*` service credentials are unscoped Atom access tokens. Scoped Atom access tokens should not be used for these service env vars until Magistrala stops using owner-wide Atom listing APIs such as `authorizedObjectIds` in service policy paths.

## Core Entity Mapping

| Magistrala concept | Atom concept                 | Meaning                                                            |
| ------------------- | ----------------------------- | -------------------------------------------------------------------- |
| Workspace           | Tenant                       | Isolation boundary for one organization, project, or environment   |
| User                | Entity with kind `human`     | A person who logs in and uses the UI/API                           |
| Device              | Entity with kind `device`    | A device or application that sends/receives data                   |
| Channel             | Resource with kind `channel` | A messaging/data path that devices can publish or subscribe to     |
| Group               | Group                        | A collection of users, devices, channels, or other grouped objects |

In simple terms:

```text
MG Workspace = Atom Tenant
MG User      = Atom Human Entity
MG Device    = Atom Device Entity
MG Channel   = Atom Channel Resource
MG Group     = Atom Group
```

## Actions, Permission Blocks, Roles, and Assignments

Atom access control has these basic parts:

| Atom word        | Simple meaning                | Example                                                   |
| ----------------- | ------------------------------ | ------------------------------------------------------------- |
| Action            | One permission verb           | `read`, `write`, `delete`, `role.manage`, `policy.manage` |
| Permission Block  | Where actions apply           | all channels in workspace `d1` can `read`, `publish`         |
| Role              | A bundle of permission blocks | `tenant-admin` bundles workspace, role, and member access    |
| Role Assignment   | Who gets a role               | give `user1` the `tenant-admin` role                      |

Read an assignment like this:

```text
Give <who> this <role>.
The role contains permission blocks that say where and what.
```

Example:

```text
Give user1 the tenant-admin role on workspace d1.
```

That means:

```text
user1 can use the tenant-admin permissions inside workspace d1.
```

## How MG Roles Work With Atom

MG UI shows actions such as:
- read
- update
- delete
- manage roles
- add/remove members
- publish
- subscribe

These are mapped to Atom actions:

| MG action                    | Atom action     |
| ----------------------------- | ----------------- |
| view/read                    | `read`          |
| create/update/edit/connect   | `write`         |
| delete/remove                | `delete`        |
| manage roles                 | `role.manage`   |
| add/remove members or access | `policy.manage` |
| channel publish              | `publish`       |
| channel subscribe            | `subscribe`     |

So when MG UI checks:

```text
Can user1 manage roles for client1?
```

Atom checks:

```text
Does user1 have role.manage on device1, or on the workspace that contains device1?
```

When MG UI checks:

```text
Can user1 add a member to channel1?
```

Atom checks:

```text
Does user1 have policy.manage on channel1, or on the workspace that contains channel1?
```

## Practical Rule

If a user is workspace admin, they usually receive a tenant-scoped role in Atom.

That tenant-scoped role can allow them to manage objects inside the workspace:
- devices
- channels
- groups
- rules
- alarms
- reports

For narrower access, create object-scoped roles. For example:

```text
Give user2 a reader role only on channel1.
```

Then user2 can read only that channel, not the whole workspace.
