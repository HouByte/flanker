# Flanker · 个人工作台

## Todo

Todo 用来记录用户想完成的事情。它支持快速记录、多标签、标签组合搜索、状态和优先级、到期提醒、备注与验收条件。

Todo 同时接受工作台和 MCP 的读写请求，并保留创建者与来源。

## 整体架构

```mermaid
flowchart TB
    subgraph Clients["调用方"]
        Admin["Wails + React 管理台"]
        Portal["Agent Portal<br/>浏览器 · 自助提问"]
        Channels["飞书 / 钉钉 / 私有化通讯软件 / Webhook"]
        ExternalMCP["外部 MCP Client"]
    end

    subgraph GoService["Go 核心服务（可独立部署）"]
        Ingress["Connector Ingress<br/>验签 · 握手 · 回执 · 去重 · 归一化"]
        MCPServer["MCP Server Adapter"]
        Gateway["能力网关<br/>身份 · Scope · 审批 · 审计 · 幂等 · 版本冲突"]
        Identity["身份与访问<br/>Workspace · User · Role · 渠道身份映射"]

        subgraph Domains["核心领域模块"]
            Todo["Todo<br/>多标签 · 搜索 · 提醒 · 活动"]
            Knowledge["知识库<br/>文档版本 · 索引 · 检索 · 引用"]
            Agent["Agent Runtime<br/>Eino · 已发布 Agent · Session / Run"]
            Other["其他工作台模块<br/>领域边界待讨论"]
        end

        Dispatcher["Notification Dispatcher<br/>目标 · 模板 · 策略 · 重试 · 回执"]
        Connector["Connector Runtime<br/>MCP Client · 原生连接器 · 发现 · 路由 · 健康状态"]
        Infra["共享基础设施<br/>模块存储与索引 · Event / Outbox · Scheduler · Delivery Log · Artifact / Secret Store"]
    end

    ExternalMCPServers["外部 MCP Server"]
    KnowledgeSources["知识与内容源"]
    BusinessServices["业务服务"]
    ModelProviders["模型提供方"]

    Admin <-->|"管理 API / 事件"| Gateway
    Portal <-->|"HTTPS / SSE"| Gateway
    ExternalMCP -->|"MCP"| MCPServer
    MCPServer --> Gateway
    Channels -->|"入站事件"| Ingress
    Ingress --> Gateway
    Gateway <--> Identity

    Gateway --> Todo
    Gateway --> Knowledge
    Gateway --> Agent
    Gateway -.-> Other
    Gateway --> Dispatcher

    Agent -.->|"检索、工具、回复与通知同样经过能力校验"| Gateway
    Agent -->|"Eino ChatModel Adapter"| ModelProviders

    Dispatcher --> Connector
    Connector -->|"回复 / 通知"| Channels
    Connector -->|"返回待入库内容"| Knowledge
    Connector -->|"MCP Client"| ExternalMCPServers
    Connector --> KnowledgeSources
    Connector --> BusinessServices
```

架构约束：

- Go 核心是业务状态和权限的唯一所有者，可以独立部署。Wails 是管理员客户端，Agent Portal 是普通用户入口。
- 所有调用经过能力网关。内置 Agent、工作台和外部 MCP Client 使用相同的权限、审批、审计和幂等规则，不能绕过能力网关直接访问模块存储。
- Agent Runtime 使用 CloudWeGo Eino 完成模型调用、Graph/ADK 编排、工具循环和中断恢复；Flanker 自己拥有 Agent 定义、Run、持久化和对外事件。
- 知识库拥有文档、索引和引用；连接器只负责外部协议和访问。平台的原始消息格式不进入 Todo、知识库或 Agent 的领域模型。
- Connector Ingress 是外部渠道入口，MCP Server Adapter 是机器调用入口，Connector Runtime 承担对外连接；三者共享授权和审计，但不是同一个概念。
- 其他工作台模块暂不预设领域职责。发布顺序不写进架构，Todo 可以作为优先实现的功能切片。

## 许可

本项目基于 [Apache License 2.0](LICENSE) 开源。

第三方依赖及内置上游技能保留各自许可；仓库内直接包含的第三方运行时和技能许可说明见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。Apache-2.0 不授予 Flanker 名称、商标或 Logo 的使用权。
