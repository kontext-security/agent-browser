# Agent Browser API Documentation

## OpenAPI Integration

This API provides OpenAPI 3.1 documentation that can be accessed in various ways:

### Swagger UI

Access the interactive Swagger UI documentation at:
```
http://localhost:8080/api/docs
```

This provides a web-based interface to explore the API, read documentation, and make test requests.

### OpenAPI Specification

The raw OpenAPI specification can be accessed at:
```
http://localhost:8080/api/docs/openapi.yaml
```

### Postman Integration

To use this API with Postman:

1. Open Postman
2. Click on "Import" in the top left corner
3. Select the "Link" tab
4. Enter the URL: `http://localhost:8080/api/docs/openapi.yaml`
5. Click "Import"

This will create a Postman collection with all endpoints pre-configured.

## Available Endpoints

| Method | Endpoint                                  | Description                                    |
|--------|-------------------------------------------|------------------------------------------------|
| GET    | /api/health                               | System health check                            |
| GET    | /api/config/export                        | Export configuration                           |
| POST   | /api/mcp/servers                          | Add a new MCP server                           |
| GET    | /api/mcp/servers                          | List all MCP servers                           |
| GET    | /api/mcp/servers/{id}                     | Get details of a specific server               |
| PUT    | /api/mcp/servers/{id}                     | Update a specific server                       |
| DELETE | /api/mcp/servers/{id}                     | Remove a specific server                       |
| GET    | /api/mcp/tools                            | List all tools                                 |
| GET    | /api/mcp/servers/{id}/tools               | List tools for a specific server               |
| POST   | /api/mcp/rediscover-tools                 | Trigger rediscovery for all tools              |
| POST   | /api/mcp/servers/{id}/rediscover-tools    | Trigger rediscovery for a specific server      |

## Test Commands

### 1. MCP Server Management

#### 1.1 Add a new MCP server

```bash
curl -X POST http://localhost:8080/api/mcp/servers \
  -H "Content-Type: application/json" \
  -d '{"name":"Test Server","url":"http://mcp-server-example.com"}' \
  -v | jq
```

#### 1.2 List all MCP servers

```bash
curl -X GET http://localhost:8080/api/mcp/servers \
  -H "Accept: application/json" \
  -v | jq
```

#### 1.3 Get a specific server

```bash
curl -X GET http://localhost:8080/api/mcp/servers/1 \
  -H "Accept: application/json" \
  -v | jq
```

#### 1.4 Update a specific server

```bash
curl -X PUT http://localhost:8080/api/mcp/servers/1 \
  -H "Content-Type: application/json" \
  -d '{"name":"Updated Server Name","url":"http://updated-url.example.com"}' \
  -v | jq
```

#### 1.5 Remove an MCP server

```bash
curl -X DELETE http://localhost:8080/api/mcp/servers/1 \
  -v | jq
```

### 2. Tool Management

#### 2.1 List all tools

```bash
curl -X GET http://localhost:8080/api/mcp/tools \
  -H "Accept: application/json" \
  -v | jq
```

#### 2.2 List tools for a specific server

```bash
curl -X GET http://localhost:8080/api/mcp/servers/1/tools \
  -H "Accept: application/json" \
  -v | jq
```

#### 2.3 Rediscover all tools

```bash
curl -X POST http://localhost:8080/api/mcp/rediscover-tools \
  -H "Content-Type: application/json" \
  -v | jq
```

#### 2.4 Rediscover tools for a specific server

```bash
curl -X POST http://localhost:8080/api/mcp/servers/1/rediscover-tools \
  -H "Content-Type: application/json" \
  -v | jq
```

### 3. Configuration Management

#### 3.1 Export config

```bash
curl -X GET http://localhost:8080/api/config/export \
  -H "Accept: application/json" \
  -v | jq
```

### 4. System

#### 4.1 Health check

```bash
curl -X GET http://localhost:8080/api/health \
  -H "Accept: application/json" | jq
```
