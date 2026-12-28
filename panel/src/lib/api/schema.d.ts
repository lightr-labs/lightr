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
      org_id: string;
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
      queued_job_id?: string;
      queue_position?: number;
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
      queue_position?: number;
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
      org_id?: string;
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
      ssl_status?: string;
      ssl_expiry?: string;
      tls_mode?: string;
      dns_provider_id?: string;
      has_tls_cert?: boolean;
      created_at?: string;
      updated_at?: string;
    };
    DetectionResult: {
      engine?: string;
      runtime?: string;
      root_dir?: string;
      port?: number;
      publish_dir?: string;
      build_cmd?: string;
      start_cmd?: string;
    };
    DNSRecordHint: {
      type: string;
      name: string;
      value: string;
      purpose?: string;
    };
    DNSCheckItem: {
      id: string;
      label: string;
      status: string;
      detail: string;
    };
    DNSResult: {
      hostname: string;
      status: string;
      expected_ipv4?: string;
      expected_ipv6?: string;
      target_hostname?: string;
      actual_ips?: string[];
      cname?: string;
      caa_records?: string[];
      caa_allowed?: boolean;
      cloudflare_proxied?: boolean;
      is_wildcard?: boolean;
      wildcard_probe_host?: string;
      required_records?: components["schemas"]["DNSRecordHint"][];
      checks?: components["schemas"]["DNSCheckItem"][];
      ssl_status: string;
      tls_mode?: string;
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
      tls_mode?: string;
      server_ipv4?: string;
      server_ipv6?: string;
      server_hostname?: string;
      required_records?: components["schemas"]["DNSRecordHint"][];
      check?: components["schemas"]["DNSResult"];
    };
    PreviewResult: {
      preview: components["schemas"]["ServiceDTO"];
      domain: components["schemas"]["DomainDTO"];
      url: string;
    };
    HostMetrics: {
      cpu_percent?: number;
      memory?: { used: number; total: number; pct: number };
      disk?: { used: number; total: number; pct: number };
      load?: { load1: number; load5: number; load15: number };
    };
    TelemetryFrame: {
      event: string;
      ts: string;
      cpu?: number;
      mem?: { used: number; total: number; pct: number };
      disk?: { used: number; total: number; pct: number };
      net?: { rx_bytes: number; tx_bytes: number; rx_rate: number; tx_rate: number };
      active_jobs?: components["schemas"]["JobDTO"][];
      containers?: { id: string; state: string; status: string }[];
      services?: components["schemas"]["ServiceDTO"][];
    };
    BusEvent: {
      id?: string;
      org_id?: string;
      event?: string;
      type?: string;
      resource?: string;
      resource_id?: string;
      status?: string;
      message?: string;
      meta?: Record<string, unknown>;
      ts: string;
    };
    LogLine: {
      seq?: number;
      event?: string;
      ts: string;
      stage?: string;
      duration_ms?: number;
      stream?: string;
      container_id?: string;
      line?: string;
    };
    ShieldStatus: {
      enabled: boolean;
      protection_enabled: boolean;
      default_policy: string;
      ssh_port: number;
      web_ports: number[];
      rules_count: number;
      active_bans: number;
      locked_accounts: number;
      deadman_pending: boolean;
      deadman_deadline?: string;
      nft_preview?: string;
    };
    ShieldRule: {
      id: string;
      proto: string;
      port_start: number;
      port_end: number;
      action: string;
      source_cidr?: string;
      enabled: boolean;
      description?: string;
    };
    ShieldLockout: {
      target: string;
      surface?: string;
      attempts?: number;
      until?: string;
      reason?: string;
    };
    SystemBackupPolicy: {
      enabled: boolean;
      cron: string;
      timezone: string;
      target: string;
      provider_id?: string;
      verify_after: boolean;
      retention_count: number;
      max_age_days: number;
      has_passphrase: boolean;
    };
    SystemBackupEntry: {
      id: string;
      key: string;
      remote_key?: string;
      location: string;
      provider_id?: string;
      created_at: string;
      duration_ms: number;
      size_bytes: number;
      sha256: string;
      payload_sha256: string;
      encrypted: boolean;
      verified: boolean;
      trigger: string;
      pinned: boolean;
      service_count: number;
      schema_version: number;
      engine_version: string;
      arch: string;
      domains?: string[];
    };
    SystemBackupTimeline: {
      total_count: number;
      retention_limit: number;
      latest_at?: string;
      latest_status?: string;
      previous_at?: string;
      next_run_at?: string;
      total_bytes: number;
      entries: components["schemas"]["SystemBackupEntry"][];
    };
    RestoreReport: {
      allowed: boolean;
      blocks?: string[];
      warnings?: string[];
    };
    MigrateStatus: {
      active: boolean;
      status: string;
      last_error?: string;
      updated_at?: string;
      can_migrate: boolean;
      arch: string;
      version: string;
    };
    RecoveryStatus: {
      can_recover: boolean;
      arch: string;
      version: string;
    };
    AuditEntry: {
      id: string;
      key_id?: string;
      user_id?: string;
      org_id?: string;
      method: string;
      path: string;
      resource?: string;
      target_id?: string;
      status: number;
      ip?: string;
      created_at: string;
    };
    LicenseStatus: {
      edition: string;
      verification: string;
      license_id?: string;
      licensee?: string;
      features: Record<string, boolean>;
      active_nodes: number;
      max_nodes: number;
      active_seats: number;
      max_seats: number;
      issued_at?: string;
      expires_at?: string;
      grace_until?: string;
      grace_active: boolean;
      expiring_soon: boolean;
      warning?: string;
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
          org_id?: string;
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
            org_id?: string;
            kind: string;
            engine: string;
            name: string;
            environment?: string;
            port?: number;
            auto_port?: boolean;
            image?: string;
            provider_id?: string;
            registry_id?: string;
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
            provider_id?: string;
            registry_id?: string;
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
        200: { content: { "application/json": components["schemas"]["DetectionResult"] } };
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
          org_id?: string;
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
            org_id?: string;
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
            org_id?: string;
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
  "/v1/rules/{id}/reveal": {
    get: {
      parameters: { path: { id: string } };
      responses: {
        200: { content: { "application/json": { id: string; config: string } } };
        403: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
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
              server_ipv4?: string;
              server_ipv6?: string;
              server_hostname?: string;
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
  "/v1/rules/{id}/reveal": {
    get: {
      parameters: { path: { id: string } };
      responses: {
        200: { content: { "application/json": { id: string; config: string } } };
        403: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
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
  "/v1/rules/{id}/reveal": {
    get: {
      parameters: { path: { id: string } };
      responses: {
        200: { content: { "application/json": { id: string; config: string } } };
        403: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/preview/domain": {
    get: {
      parameters: { query?: { check?: string } };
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
  "/v1/system/metrics": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["HostMetrics"] } };
        403: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/system/metrics/history": {
    get: {
      parameters: { query?: { service_id?: string; range?: string } };
      responses: {
        200: {
          content: {
            "application/json": {
              metrics: Record<string, unknown>[];
            };
          };
        };
        403: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/services/{id}/stats": {
    get: {
      parameters: { path: { id: string } };
      responses: {
        200: { content: { "application/json": Record<string, unknown> } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/shield/status": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["ShieldStatus"] } };
        403: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/shield/confirm": {
    post: {
      responses: {
        200: { content: { "application/json": { confirmed: boolean } } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/shield/rules": {
    get: {
      responses: {
        200: {
          content: {
            "application/json": { rules: components["schemas"]["ShieldRule"][] };
          };
        };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
    post: {
      requestBody: {
        content: {
          "application/json": {
            proto: string;
            port_start: number;
            port_end?: number;
            action: string;
            source_cidr?: string;
            enabled: boolean;
            description?: string;
          };
        };
      };
      responses: {
        201: { content: { "application/json": components["schemas"]["ShieldRule"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/shield/rules/{id}": {
    delete: {
      parameters: { path: { id: string } };
      responses: {
        204: { content: never };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/shield/lockouts": {
    get: {
      responses: {
        200: {
          content: {
            "application/json": {
              accounts: components["schemas"]["ShieldLockout"][];
              sources: components["schemas"]["ShieldLockout"][];
            };
          };
        };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/shield/lockouts/unlock": {
    post: {
      requestBody: { content: { "application/json": { account?: string; ip?: string } } };
      responses: {
        200: { content: { "application/json": { unlocked: boolean; unbanned: boolean } } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/shield/bans": {
    post: {
      requestBody: { content: { "application/json": { ip: string; reason?: string } } };
      responses: {
        201: { content: { "application/json": Record<string, unknown> } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/system/backups/policy": {
    get: {
      responses: {
        200: {
          content: {
            "application/json": {
              policy: components["schemas"]["SystemBackupPolicy"];
              next_run_at: string;
            };
          };
        };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
    put: {
      requestBody: {
        content: {
          "application/json": {
            enabled: boolean;
            cron: string;
            timezone: string;
            target: string;
            provider_id?: string;
            verify_after?: boolean;
            retention_count: number;
            max_age_days: number;
            passphrase?: string;
          };
        };
      };
      responses: {
        200: { content: { "application/json": Record<string, unknown> } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/system/backups": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["SystemBackupTimeline"] } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
    post: {
      requestBody: {
        content: {
          "application/json": {
            passphrase?: string;
            target?: string;
            verify_after?: boolean;
            allow_key_only?: boolean;
          };
        };
      };
      responses: {
        202: { content: { "application/json": components["schemas"]["JobDTO"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/system/backups/{id}": {
    delete: {
      parameters: { path: { id: string } };
      responses: {
        204: { content: never };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/system/backups/{id}/pin": {
    post: {
      parameters: { path: { id: string } };
      requestBody: { content: { "application/json": { pinned: boolean } } };
      responses: {
        200: { content: { "application/json": Record<string, unknown> } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/system/backups/{id}/verify": {
    post: {
      parameters: { path: { id: string } };
      responses: {
        202: { content: { "application/json": components["schemas"]["JobDTO"] } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/system/backups/{id}/analyze": {
    post: {
      parameters: { path: { id: string } };
      requestBody: { content: { "application/json": { passphrase?: string } } };
      responses: {
        200: { content: { "application/json": components["schemas"]["RestoreReport"] } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/system/backups/{id}/restore": {
    post: {
      parameters: { path: { id: string } };
      requestBody: {
        content: { "application/json": { passphrase?: string; confirm_warnings?: boolean } };
      };
      responses: {
        202: { content: { "application/json": components["schemas"]["JobDTO"] } };
        409: { content: { "application/json": components["schemas"]["RestoreReport"] } };
      };
    };
  };
  "/v1/migrate/status": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["MigrateStatus"] } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/migrate/receive": {
    post: {
      requestBody: { content: { "application/json": { key: string } } };
      responses: {
        200: { content: { "application/json": Record<string, unknown> } };
        403: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/migrate/resume": {
    post: {
      responses: {
        200: { content: { "application/json": Record<string, unknown> } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/recovery/status": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["RecoveryStatus"] } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/system/audits": {
    get: {
      parameters: {
        query?: {
          method?: string;
          resource?: string;
          target_id?: string;
          limit?: number;
        };
      };
      responses: {
        200: {
          content: {
            "application/json": {
              audits: components["schemas"]["AuditEntry"][];
              pagination: components["schemas"]["Pagination"];
            };
          };
        };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/license": {
    get: {
      responses: {
        200: { content: { "application/json": components["schemas"]["LicenseStatus"] } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
    post: {
      requestBody: { content: { "application/json": { key: string } } };
      responses: {
        200: { content: { "application/json": components["schemas"]["LicenseStatus"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
    delete: {
      responses: {
        200: { content: { "application/json": components["schemas"]["LicenseStatus"] } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/orgs": {
    get: {
      responses: {
        200: { content: { "application/json": { orgs: components["schemas"]["OrgDTO"][] } } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
    post: {
      requestBody: { content: { "application/json": { name: string; slug?: string } } };
      responses: {
        201: { content: { "application/json": components["schemas"]["OrgDTO"] } };
        400: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/orgs/{id}": {
    get: {
      parameters: { path: { id: string } };
      responses: {
        200: { content: { "application/json": components["schemas"]["OrgDTO"] } };
        403: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
        404: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
  "/v1/orgs/{id}/audits": {
    get: {
      parameters: {
        path: { id: string };
        query?: { method?: string; resource?: string; limit?: number };
      };
      responses: {
        200: { content: { "application/json": { audits: components["schemas"]["AuditEntry"][] } } };
        403: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
        500: { content: { "application/json": components["schemas"]["ErrorResponse"] } };
      };
    };
  };
}

export type operations = Record<string, never>;
