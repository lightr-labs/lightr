/**
 * OpenAPI 3.1 TypeScript types aligned 1:1 with engine/api/*.go.
 * Refresh against a live engine via:
 *   LIGHTR_OPENAPI_URL=https://api.example.com/v1/openapi.json npm run api:gen
 */

export interface components {
  schemas: {
    ErrorResponse: { error: string };
    HealthResponse: { ok: boolean };
    SystemInfo: {
      version: string;
      hostname: string;
      uptime_sec: number;
      go_version: string;
    };
    AuthStatus: {
      initialized: boolean;
      can_migrate: boolean;
      can_recover: boolean;
      mode: string;
    };
    PublicAuthProvider: { key: string; label: string };
    AuthCapabilities: {
      initialized: boolean;
      mode: string;
      password_login: boolean;
      passkeys: boolean;
      providers: components["schemas"]["PublicAuthProvider"][];
      edition?: string;
      features?: Record<string, boolean>;
    };
    UserDTO: {
      id: string;
      email: string;
      username?: string;
      name: string;
      role: string;
      totp_enabled?: boolean;
      password_enabled?: boolean;
      disabled?: boolean;
      created_at?: string;
      updated_at?: string;
    };
    OrgDTO: {
      id: string;
      name: string;
      slug: string;
      role?: string;
      created_at?: string;
      updated_at?: string;
    };
    ProjectDTO: {
      id: string;
      org_id: string;
      name: string;
      network: string;
      created_at?: string;
      updated_at?: string;
    };
    SetupRequest: {
      email: string;
      username: string;
      name: string;
      password: string;
      org_name: string;
      org_slug: string;
      project_name: string;
    };
    SetupResponse: {
      user: components["schemas"]["UserDTO"];
      org: components["schemas"]["OrgDTO"];
      project: components["schemas"]["ProjectDTO"];
    };
    LoginRequest: {
      login: string;
      password: string;
      totp_code?: string;
      recovery_code?: string;
    };
    AuthSessionResponse: {
      user: components["schemas"]["UserDTO"];
      active_org_id: string;
    };
    PrincipalDTO: {
      id?: string;
      email?: string;
      username?: string;
      name?: string;
      role: string;
      key_id?: string;
      totp_enabled?: boolean;
      password_enabled?: boolean;
    };
    PasskeyLoginOptions: {
      challenge: string;
      rpId: string;
      origin: string;
    };
    PasskeyLoginVerify: {
      challenge: string;
      credential_id: string;
      client_data_json: string;
      auth_data: string;
      signature: string;
    };
    OAuthStartResponse: {
      auth_url: string;
      state: string;
      callback_url: string;
    };
    OAuthCallbackRequest: {
      code: string;
      state: string;
    };
    HandshakeResult: {
      allowed: boolean;
      lock_state?: string;
      reason?: string;
      requested_version?: string;
      backend_version: string;
      capability_version: string;
      gate_mode: string;
      allowed_versions: string[];
      min_version?: string;
      paired_frontend?: string;
      sync_status: string;
      transition_active: boolean;
      manual_only: boolean;
      edition?: string;
      features?: Record<string, boolean>;
    };
    Pagination: {
      total: number;
      page: number;
      limit: number;
      has_more: boolean;
      sort: string;
      order: string;
    };
    ServiceDTO: {
      id: string;
      project_id: string;
      node_id: string;
      parent_id?: string;
      provider_id?: string;
      registry_id?: string;
      kind: string;
      engine: string;
      name: string;
      code: string;
      environment: string;
      state: string;
      container_id?: string;
      port: number;
      auto_port: boolean;
      image?: string;
      has_password?: boolean;
      has_hook_token?: boolean;
      replica_count?: number;
      created_at: string;
      updated_at: string;
    };
    JobDTO: {
      id: string;
      service_id?: string;
      schedule_id?: string;
      provider_id?: string;
      kind: string;
      status: string;
      commit_sha?: string;
      image_tag?: string;
      artifact_key?: string;
      size_bytes: number;
      sha256?: string;
      exit_code?: number;
      created_at: string;
      started_at?: string;
      finished_at?: string;
    };
    BuildRecord: {
      job_id: string;
      kind: string;
      status: string;
      image_tag?: string;
      commit_sha?: string;
      active: boolean;
      pinned: boolean;
      created_at: string;
      finished_at?: string;
    };
    BuildPolicy: {
      auto_prune: boolean;
      image_retention: number;
      pinned_job_ids: string[];
    };
    EnvView: {
      id: string;
      project_id?: string;
      service_id?: string;
      environment?: string;
      key: string;
      value: string;
      encrypted: boolean;
      build_arg: boolean;
      created_at: string;
      updated_at: string;
    };
    DomainDTO: {
      id: string;
      service_id: string;
      hostname: string;
      kind?: string;
      port: number;
      https: boolean;
      dns_status?: string;
      dns_checked_at?: string;
      ssl_status?: string;
      ssl_expires_at?: string;
      tls_mode?: string;
      dns_provider_id?: string;
      has_tls_cert?: boolean;
      created_at?: string;
    };
    DNSResult: {
      hostname: string;
      status: string;
      expected_ipv4?: string;
      expected_ipv6?: string;
      actual_ips?: string[];
      cname?: string;
      caa_records?: string[];
      ssl_status: string;
      ssl_issuer?: string;
      ssl_expiry?: string;
      error?: string;
      checked_at: string;
    };
    RuleView: {
      id: string;
      domain_id?: string;
      kind: string;
      name: string;
      config: string;
      encrypted: boolean;
      priority: number;
      enabled: boolean;
    };
    UpgradePlan: {
      service_id: string;
      kind: string;
      engine: string;
      upgrade_type: string;
      from_version: string;
      to_version: string;
      from_major?: number;
      to_major?: number;
      requires_logical_dump: boolean;
      quarantine_hours: number;
      warnings?: string[];
    };
    PreviewDomain: {
      wildcard_domain: string;
      verified: boolean;
      dns_provider_id: string;
    };
    PreviewResult: {
      preview: components["schemas"]["ServiceDTO"];
      domain: components["schemas"]["DomainDTO"];
      url: string;
    };
  };
}

export interface paths {
  "/healthz": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["HealthResponse"] } };
      };
    };
  };
  "/v1/system/info": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["SystemInfo"] } };
        401: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/status": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["AuthStatus"] } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/capabilities": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["AuthCapabilities"] } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/me": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["PrincipalDTO"] } };
        401: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/setup": {
    post: {
      requestBody: { content: { "application/json": components["schemas"]["SetupRequest"] } };
      responses: {
        201: { content: { "application/json": components["schemas"]["SetupResponse"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
        403: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
        409: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/login": {
    post: {
      requestBody: { content: { "application/json": components["schemas"]["LoginRequest"] } };
      responses: {
        200: { content: { "application/json": components["schemas"]["AuthSessionResponse"] } };
        401: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
        429: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/logout": {
    post: { responses: { 204: { content: never } } };
  };
  "/v1/auth/passkey/login/options": {
    post: {
      responses: {
        200: { content: { "application/json": components["schemas"]["PasskeyLoginOptions"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/passkey/login/verify": {
    post: {
      requestBody: { content: { "application/json": components["schemas"]["PasskeyLoginVerify"] } };
      responses: {
        200: { content: { "application/json": components["schemas"]["AuthSessionResponse"] } };
        401: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/oauth/{kind}/start": {
    post: {
      parameters: { path: { kind: string } };
      responses: {
        200: { content: { "application/json": components["schemas"]["OAuthStartResponse"] } };
        404: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/auth/oauth/{kind}/callback": {
    post: {
      parameters: { path: { kind: string } };
      requestBody: { content: { "application/json": components["schemas"]["OAuthCallbackRequest"] } };
      responses: {
        200: { content: { "application/json": components["schemas"]["AuthSessionResponse"] } };
        401: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/release/handshake": {
    get: {
      parameters: { query?: { frontend_version?: string } };
      responses: {
        200: { content: { "application/json": components["schemas"]["HandshakeResult"] } };
      };
    };
  };
  "/v1/projects": {
    get: {
      parameters: { query?: { q?: string; page?: number; limit?: number } };
      responses: {
        200: {
          content: {
            "application/json": {
              projects: components["schemas"]["ProjectDTO"][];
              pagination: components["schemas"]["Pagination"];
            };
          };
        };
        401: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services": {
    get: {
      parameters: {
        query?: {
          project_id?: string;
          kind?: string;
          q?: string;
          status?: string;
          page?: number;
          limit?: number;
        };
      };
      responses: {
        200: {
          content: {
            "application/json": {
              services: components["schemas"]["ServiceDTO"][];
              pagination: components["schemas"]["Pagination"];
            };
          };
        };
        401: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
    post: {
      requestBody: {
        content: {
          "application/json": {
            project_id: string;
            kind: string;
            engine: string;
            name: string;
            environment?: string;
            port?: number;
            auto_port?: boolean;
            image?: string;
            spec_json?: string;
            magic_domain?: boolean;
          };
        };
      };
      responses: {
        201: {
          content: {
            "application/json":
              | components["schemas"]["ServiceDTO"]
              | {
                  service: components["schemas"]["ServiceDTO"];
                  domain?: components["schemas"]["DomainDTO"];
                };
          };
        };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}": {
    get: {
      parameters: { path: { id: string } };
      responses: {
        200: { content: { "application/json": components["schemas"]["ServiceDTO"] } };
        404: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
    patch: {
      parameters: { path: { id: string } };
      requestBody: {
        content: {
          "application/json": {
            name?: string;
            environment?: string;
            engine?: string;
            port?: number;
            auto_port?: boolean;
            image?: string;
            spec_json?: string;
          };
        };
      };
      responses: {
        200: { content: { "application/json": components["schemas"]["ServiceDTO"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
    delete: {
      parameters: { path: { id: string } };
      responses: {
        204: { content: never };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}/deploy": {
    post: {
      parameters: { path: { id: string } };
      requestBody: { content: { "application/json": { no_cache?: boolean } } };
      responses: {
        202: { content: { "application/json": components["schemas"]["JobDTO"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}/start": {
    post: {
      parameters: { path: { id: string } };
      responses: {
        200: { content: { "application/json": components["schemas"]["ServiceDTO"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}/stop": {
    post: {
      parameters: { path: { id: string } };
      responses: {
        200: { content: { "application/json": components["schemas"]["ServiceDTO"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}/restart": {
    post: {
      parameters: { path: { id: string } };
      responses: {
        200: { content: { "application/json": components["schemas"]["ServiceDTO"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}/detect": {
    post: {
      parameters: { path: { id: string } };
      responses: {
        200: { content: { "application/json": Record<string, unknown> } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}/hook": {
    post: {
      parameters: { path: { id: string } };
      responses: {
        200: { content: { "application/json": Record<string, unknown> } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}/magicdomain": {
    post: {
      parameters: { path: { id: string } };
      responses: {
        201: { content: { "application/json": components["schemas"]["DomainDTO"] } };
        409: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}/builds": {
    get: {
      parameters: { path: { id: string }; query?: { page?: number; limit?: number } };
      responses: {
        200: {
          content: {
            "application/json": {
              builds: components["schemas"]["BuildRecord"][];
              policy: components["schemas"]["BuildPolicy"];
              pagination: components["schemas"]["Pagination"];
            };
          };
        };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}/builds/{job}/activate": {
    post: {
      parameters: { path: { id: string; job: string } };
      responses: {
        202: { content: { "application/json": components["schemas"]["JobDTO"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}/builds/{job}/pin": {
    post: {
      parameters: { path: { id: string; job: string } };
      requestBody: { content: { "application/json": { pinned: boolean } } };
      responses: {
        200: { content: { "application/json": components["schemas"]["BuildPolicy"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}/builds/retention": {
    patch: {
      parameters: { path: { id: string } };
      requestBody: {
        content: {
          "application/json": { auto_prune?: boolean; image_retention?: number };
        };
      };
      responses: {
        200: { content: { "application/json": components["schemas"]["BuildPolicy"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}/upgrade/preflight": {
    post: {
      parameters: { path: { id: string } };
      requestBody: { content: { "application/json": { target_version: string } } };
      responses: {
        200: { content: { "application/json": components["schemas"]["UpgradePlan"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}/upgrade": {
    post: {
      parameters: { path: { id: string } };
      requestBody: { content: { "application/json": { target_version: string } } };
      responses: {
        202: {
          content: {
            "application/json": {
              job: components["schemas"]["JobDTO"];
              plan: components["schemas"]["UpgradePlan"];
            };
          };
        };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}/preview": {
    post: {
      parameters: { path: { id: string } };
      requestBody: {
        content: {
          "application/json": {
            pr_number?: number;
            branch?: string;
            commit_sha?: string;
          };
        };
      };
      responses: {
        201: { content: { "application/json": components["schemas"]["PreviewResult"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}/preview/{pid}": {
    delete: {
      parameters: { path: { id: string; pid: string } };
      responses: {
        204: { content: never };
        404: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/envs": {
    get: {
      parameters: {
        query?: {
          service_id?: string;
          project_id?: string;
          environment?: string;
          q?: string;
        };
      };
      responses: {
        200: {
          content: {
            "application/json": {
              envs: components["schemas"]["EnvView"][];
              pagination: components["schemas"]["Pagination"];
            };
          };
        };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
    post: {
      requestBody: {
        content: {
          "application/json": {
            project_id?: string;
            service_id?: string;
            environment?: string;
            key: string;
            value: string;
            encrypted?: boolean;
            build_arg?: boolean;
          };
        };
      };
      responses: {
        200: { content: { "application/json": components["schemas"]["EnvView"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/envs/bulk": {
    post: {
      requestBody: {
        content: {
          "application/json": {
            project_id?: string;
            service_id?: string;
            environment?: string;
            raw: string;
            encrypted?: boolean;
            build_arg?: boolean;
          };
        };
      };
      responses: {
        200: {
          content: {
            "application/json": { envs: components["schemas"]["EnvView"][] };
          };
        };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/envs/{id}/reveal": {
    get: {
      parameters: { path: { id: string } };
      responses: {
        200: {
          content: {
            "application/json": {
              id: string;
              key: string;
              value: string;
              encrypted: boolean;
            };
          };
        };
        403: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/envs/{id}": {
    delete: {
      parameters: { path: { id: string } };
      responses: {
        204: { content: never };
        404: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/domains": {
    get: {
      parameters: { query?: { service_id?: string; q?: string; status?: string } };
      responses: {
        200: {
          content: {
            "application/json": {
              domains: components["schemas"]["DomainDTO"][];
              pagination: components["schemas"]["Pagination"];
            };
          };
        };
        403: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
    post: {
      requestBody: {
        content: {
          "application/json": {
            service_id: string;
            hostname: string;
            port?: number;
            https?: boolean;
          };
        };
      };
      responses: {
        201: { content: { "application/json": components["schemas"]["DomainDTO"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/domains/{id}": {
    delete: {
      parameters: { path: { id: string } };
      responses: {
        204: { content: never };
        404: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/domains/{id}/verify": {
    post: {
      parameters: { path: { id: string } };
      responses: {
        200: { content: { "application/json": components["schemas"]["DNSResult"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/domains/{id}/tls": {
    post: {
      parameters: { path: { id: string } };
      requestBody: {
        content: {
          "application/json": {
            tls_mode: string;
            cert_pem?: string;
            key_pem?: string;
            dns_provider_id?: string;
          };
        };
      };
      responses: {
        200: { content: { "application/json": components["schemas"]["DomainDTO"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/dns/check": {
    post: {
      requestBody: { content: { "application/json": { hostname: string } } };
      responses: {
        200: { content: { "application/json": components["schemas"]["DNSResult"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/rules": {
    get: {
      parameters: { query?: { domain_id?: string; q?: string } };
      responses: {
        200: {
          content: {
            "application/json": {
              rules: components["schemas"]["RuleView"][];
              pagination: components["schemas"]["Pagination"];
            };
          };
        };
        403: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
    post: {
      requestBody: {
        content: {
          "application/json": {
            domain_id?: string;
            kind: string;
            name: string;
            config: string;
            encrypted?: boolean;
            priority?: number;
            enabled?: boolean;
          };
        };
      };
      responses: {
        201: { content: { "application/json": components["schemas"]["RuleView"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/rules/{id}": {
    put: {
      parameters: { path: { id: string } };
      requestBody: {
        content: {
          "application/json": {
            name?: string;
            config?: string;
            encrypted?: boolean;
            priority?: number;
            enabled?: boolean;
          };
        };
      };
      responses: {
        200: { content: { "application/json": components["schemas"]["RuleView"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
    delete: {
      parameters: { path: { id: string } };
      responses: {
        204: { content: never };
        404: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/preview/domain": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["PreviewDomain"] } };
        403: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
    put: {
      requestBody: {
        content: {
          "application/json": {
            wildcard_domain: string;
            dns_provider_id?: string;
          };
        };
      };
      responses: {
        200: { content: { "application/json": components["schemas"]["PreviewDomain"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/jobs": {
    get: {
      parameters: { query?: { service_id?: string; limit?: number } };
      responses: {
        200: {
          content: {
            "application/json": {
              jobs: components["schemas"]["JobDTO"][];
              pagination: components["schemas"]["Pagination"];
            };
          };
        };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
}

export type operations = Record<string, never>;
