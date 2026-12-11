<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/img/magistrala-logo-dark.svg">
  <img src="docs/img/magistrala-logo-light.svg" alt="Magistrala" width="340">
</picture>

### Connect devices. Control access. Own your data.

The open-source IoT platform you run yourself.

**Made with ❤ by [Abstract Machines](https://absmach.eu/)**

[![Build Status](https://github.com/absmach/magistrala/actions/workflows/build.yaml/badge.svg?branch=main)](https://github.com/absmach/magistrala/actions/workflows/build.yaml)
[![Ask DeepWiki](https://deepwiki.com/badge.svg)](https://deepwiki.com/absmach/magistrala)
[![Check License Header](https://github.com/absmach/magistrala/actions/workflows/check-license.yaml/badge.svg?branch=main)](https://github.com/absmach/magistrala/actions/workflows/check-license.yaml)
[![Check Generated Files](https://github.com/absmach/magistrala/actions/workflows/check-generated-files.yaml/badge.svg?branch=main)](https://github.com/absmach/magistrala/actions/workflows/check-generated-files.yaml)
[![Coverage](https://codecov.io/gh/absmach/magistrala/graph/badge.svg?token=nPCEr5nW8S)](https://codecov.io/gh/absmach/magistrala)
[![License](https://img.shields.io/badge/license-Apache%20v2.0-blue.svg)](LICENSE)
[![Matrix](https://img.shields.io/matrix/supermq%3Amatrix.org?label=Chat&style=flat&logo=matrix&logoColor=white)](https://matrix.to/#/#supermq:matrix.org)

💡 [Get Started](#-quick-start)&ensp;•&ensp;🌐 [Website](https://www.absmach.eu/products/magistrala/)&ensp;•&ensp;📚 [Documentation](https://www.absmach.eu/docs/magistrala)&ensp;•&ensp;🤝 [Contributing](CONTRIBUTING.md)&ensp;•&ensp;💬 [Chat](https://matrix.to/#/#supermq:matrix.org)

</div>

## 🚀 Quick Start

You need Git, GNU Make, OpenSSL, and Docker with the Compose plugin.

```bash
git clone https://github.com/absmach/magistrala.git
cd magistrala
make run_latest args=-d
```

The first run generates certificates and secrets, then pulls the images. When it
finishes, open **http://localhost:3000** and sign in:

| Username | Password   |
| -------- | ---------- |
| `admin`  | `12345678` |

> [!WARNING]
> These defaults are for local evaluation. Before exposing a deployment to a
> network, change the passwords and secrets in `docker/.env`.

Stop the stack with `make run_latest down`.

### Send your first message

1. Create a workspace and open it. Its ID is in the page URL.
2. Under **Channels**, create a channel.
3. Under **Devices**, create a device and choose its **Key**.
4. In the device's **Connections** tab, connect the channel with **Publish** and
   **Subscribe**.
5. Publish as the device, using the IDs from the UI:

```bash
curl -i -u "<device_id>:<device_key>" \
  -H "Content-Type: application/senml+json" \
  -d '[{"bn":"sensor:","n":"temperature","u":"Cel","v":21.5}]' \
  http://localhost/http/m/<workspace_id>/c/<channel_id>
```

A `200` means the message was accepted. The same credentials and topic work over
MQTT on port `1883`:

```bash
mosquitto_sub -h localhost -u "<device_id>" -P "<device_key>" \
  -t "m/<workspace_id>/c/<channel_id>"
```

### Next steps

- [User guide](https://www.absmach.eu/docs/magistrala): workspaces, members, devices, and messaging
- [Command line](#-command-line): manage Magistrala from a terminal
- [Docker deployment](docker/README.md): TLS, certificates, secrets, and configuration

## 🌍 Introduction

Magistrala is an open-source IoT platform built for engineers who need full control over their messaging, device management, and data pipelines.

It is built on top of [FluxMQ](https://github.com/absmach/fluxmq), a modern message broker designed for both messaging and event streams. Magistrala provides everything around it: identity, access control, device provisioning, data processing, and observability.

IoT systems usually involve brokers, databases, rule engines, and custom services. Magistrala does not pretend those pieces disappear. It provides a coherent framework for integrating them into a single system with a consistent model for identity, access control, messaging, and observability.

**What it is:**
- An event-driven IoT middleware platform
- A unified control plane for devices, users, and data
- A foundation for building scalable IoT systems

**What it is not:**
- Not just an MQTT broker
- Not a black-box SaaS
- Not tied to a single cloud or vendor

---

## 💪 Key Benefits

- **A Coherent System, Not a Mess of Integrations**
  Build IoT systems from multiple components without ending up with fragmented security, messaging, and operations.

- **Event-Driven at the Core**
  Everything is built around events — enabling real-time processing, streaming, and scalable data flows.

- **Protocol-Native, Not Forced Abstractions**
  MQTT, HTTP, WebSocket, and CoAP are treated as first-class citizens, each with their own semantics.

- **Security Built Into the Model**
  Identity, authentication, and authorization are part of the system design — not bolted on later.

- **Flexible by Design**
  Start simple or build complex systems — without changing platforms or rewriting your architecture.

- **Runs Where You Need It**
  Cloud, edge, or hybrid — no vendor lock-in, no hidden dependencies.

---

## ✨ Features

Magistrala provides a complete set of building blocks for IoT systems — from device connectivity to data processing and observability — without forcing a rigid architecture.

### 🔐 Identity & Access

- Multi-tenant workspaces for isolating environments
- Users, roles, and organizational hierarchies
- Fine-grained access control (ABAC + RBAC)
- Mutual TLS (X.509) and JWT-based authentication
- Personal Access Tokens (PATs) with scoping and revocation

### 🔌 Connectivity

- Native support for MQTT, HTTP, WebSocket, and CoAP
- Consistent authentication and authorization across protocols
- Designed for both cloud services and constrained devices

### 📦 Device & Application Model

- Device provisioning and lifecycle management
- Channels for grouping and controlling message flow
- Application-level grouping and sharing of devices
- Simple but flexible communication model

### ⚙️ Processing & Automation

- Rules engine for message processing and routing*
- Alarms and triggers for reacting to events*
- Dashboards and reports*
- Scheduled actions for time-based workflows
- Event-driven architecture as the foundation

\* Community Edition includes a preview limited to one rule, alarm, dashboard, and
report. [Compare editions](https://www.absmach.eu/magistrala/pricing/).

### 📊 Observability

- Audit logs for tracking system activity (Enterprise Edition)
- Metrics and tracing via Prometheus and OpenTelemetry
- Built-in visibility into system behavior and data flows

### 🚀 Deployment & Operations

- Container-native (Docker, Kubernetes)
- Designed for cloud, edge, and hybrid deployments
- Works with external storage and processing systems
- Scales from small setups to production environments

### 🧑‍💻 Developer Experience

- CLI and SDKs for fast integration
- Straightforward APIs and concepts
- Documentation focused on getting you running quickly

---

## 💻 Command Line

```bash
make cli
TOKEN=$(./build/cli login admin 12345678 | jq -r .token)
./build/cli --token "$TOKEN" workspaces list
```

This needs Go and [jq](https://jqlang.org/). See [cli/README.md](cli/README.md)
for all commands.

---

## 🧩 IoT Platform Framework

We call Magistrala a **framework**, not just a platform.

It is extremely flexible and lets you build systems the way you want — from simple prototypes to complex, large-scale deployments — without forcing you into rigid patterns.

At the same time, it avoids the typical complexity of many IoT platforms, where you need to learn an entirely new set of concepts before you can even get started.

Magistrala is built around a small number of main concepts:
- users
- devices
- channels
- messages
- policies

Most engineers are already familiar with these ideas, so you can start building immediately.

You can keep things simple:
- connect devices
- send messages
- store data

Or you can go deeper:
- define complex access control policies
- build event-driven pipelines
- integrate custom processing and automation

Magistrala scales with your needs — simple when you want it, powerful when you need it.

---

## 📚 Learn More

- [How Magistrala uses Atom](docs/atom-integration.md): identity, roles, and permissions
- [Docker deployment](docker/README.md): certificates, secrets, broker, and TLS
- [CLI reference](cli/README.md)
- [Contributing](CONTRIBUTING.md)

---

## License

Apache-2.0
