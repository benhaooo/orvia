export interface Provider {
  id: string;
  type: "oidc";
  /** The login button's text. */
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
  /** Omit or empty to keep the stored secret. */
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
  /** Register this at the identity provider. */
  redirectUrl: string;
  /** A Feishu app is connected, so the login page offers Feishu. */
  feishu: boolean;
  providers: Provider[];
}
