export type AuthMode = "none" | "shared" | "user_oauth" | "identity" | "platform";
export type Transport = "auto" | "streamable" | "sse";

export interface Access {
  all: boolean;
  users?: string[];
  departments?: { id: string; name: string }[];
}

export interface Connector {
  id: string;
  /** "mcp", or a native tool pack Orvia implements ("feishu"): no address, credentials or test; can't be deleted. */
  kind: string;
  slug: string;
  name: string;
  description: string;
  template: string | null;
  url: string;
  transport: Transport;
  auth: AuthMode;
  instructions: string;
  timeoutSeconds: number;
  access: Access;
  enabled: boolean;
  status: "unknown" | "ok" | "error";
  statusDetail: string | null;
  checkedAt: string | null;
  toolsChanged: boolean;
  createdAt: string;
  updatedAt: string;
  credential: { header?: string; valueHint?: string; hasClientSecret?: boolean; identityKey?: string };
  oauth?: { clientId?: string; manual: boolean; authorizationEndpoint?: string };
  /** A picture the admin linked; null shows the template's icon. */
  iconUrl: string | null;
  stats?: { toolCount: number; enabledTools: number; newTools: number; grants: number; calls7d: number };
}

export interface ConnectorTool {
  name: string;
  key: string;
  title: string;
  description: string;
  inputSchema: { properties?: Record<string, { type?: string; description?: string }>; required?: string[] };
  readOnly: boolean;
  destructive: boolean;
  label: string;
  note: string;
  enabled: boolean;
  confirm: boolean;
  isNew: boolean;
  removed: boolean;
}

export interface ConnectorDetail extends Connector {
  tools: ConnectorTool[];
  usage: { agents: { id: string; name: string; tools: number }[]; calls: number; errors: number; people: number; grants: number };
  redirectUri: string;
  identityHeader: string;
}

export interface Template {
  id: string;
  name: string;
  slug: string;
  description: string;
  url: string;
  transport: Transport;
  auth: AuthMode;
  hint: string;
}

export interface TestResult {
  ok: boolean;
  error?: string;
  needsAuth?: boolean;
  authUrl?: string;
  server?: string;
  transport?: string;
  tools: number;
  added: number;
  removed: number;
}

/** A create, or a change of some settings. Secrets left empty keep their stored value. */
export interface ConnectorInput {
  name?: string;
  slug?: string;
  description?: string;
  template?: string;
  url?: string;
  transport?: Transport;
  auth?: AuthMode;
  header?: string;
  value?: string;
  clientId?: string;
  clientSecret?: string;
  instructions?: string;
  timeoutSeconds?: number;
  access?: Access;
  enabled?: boolean;
  regenerateKey?: boolean;
  /** Empty goes back to the template's icon. */
  iconUrl?: string;
}

export interface ToolChange {
  name: string;
  enabled: boolean;
  label: string;
  note: string;
  confirm: boolean;
}

export const AUTH_LABEL: Record<AuthMode, string> = {
  none: "无需认证",
  shared: "共享凭据",
  user_oauth: "员工本人授权",
  identity: "身份透传",
  platform: "员工关联的平台账号",
};

export const AUTH_HINT: Record<AuthMode, string> = {
  none: "内网服务或公开数据，不带任何凭据",
  shared: "管理员填一个 API Key 或令牌，所有员工共用它的权限",
  user_oauth: "每个员工第一次用到时用自己的账号授权，只能看到自己有权限的内容",
  identity: "每次调用带上签名的员工身份，公司自己的服务校验签名后按员工权限返回",
  platform: "用员工自己关联的飞书账号，只能看到他本来有权限的内容",
};

export const AUTH_SHORT: Record<AuthMode, string> = {
  none: "无需认证",
  shared: "共享凭据",
  user_oauth: "员工本人",
  identity: "身份透传",
  platform: "员工本人",
};
