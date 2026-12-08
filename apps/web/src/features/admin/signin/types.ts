export interface Provider {
  id: string;
  type: "oidc";
  /** 登录按钮上展示的文本。 */
  name: string;
  issuer: string;
  clientId: string;
  hasSecret: boolean;
  scopes: string;
  enabled: boolean;
  autoCreate: boolean;
  allowedDomains: string[];
}

export interface ProviderInput {
  name: string;
  issuer: string;
  clientId: string;
  /** 留空或省略则保留已保存的密钥。 */
  clientSecret?: string;
  scopes: string;
  enabled: boolean;
  autoCreate: boolean;
  allowedDomains: string[];
}

export interface SignInSettings {
  company: string;
  memberPassword: boolean;
  autoRedirect: boolean;
  /** 需在身份提供商（IdP）后台登记的回调地址。 */
  redirectUrl: string;
  /** 是否已接入飞书应用（开启后登录页会提供飞书登录入口）。 */
  feishu: boolean;
  providers: Provider[];
}
