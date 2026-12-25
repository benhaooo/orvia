export interface Provider {
  /** 登录按钮上展示的文本。 */
  name: string;
  issuer: string;
  clientId: string;
  hasSecret: boolean;
  scopes: string;
  enabled: boolean;
}

export interface ProviderInput {
  name: string;
  issuer: string;
  clientId: string;
  /** 留空或省略则保留已保存的密钥。 */
  clientSecret?: string;
  scopes: string;
  enabled: boolean;
}

export interface SignInSettings {
  company: string;
  memberPassword: boolean;
  autoRedirect: boolean;
  autoJoin: boolean;
  allowedDomains: string[];
  /** 需在身份源后台登记的回调地址。 */
  redirectUrl: string;
  /** 是否已接入飞书应用（开启后登录页会提供飞书登录入口）。 */
  feishu: boolean;
  /** 企业的 OIDC 身份源；没有配置时为 null。 */
  oidc: Provider | null;
}

export type SignInSettingsInput = Pick<
  SignInSettings,
  "company" | "memberPassword" | "autoRedirect" | "autoJoin" | "allowedDomains"
>;
