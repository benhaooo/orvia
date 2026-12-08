export interface Me {
  id: string;
  name: string;
  avatarUrl: string | null;
  role: "admin" | "member";
  email: string | null;
  hasPassword: boolean;
}

export interface SignInMethod {
  id: string;
  type: "oidc" | "feishu";
  /** The button's text. */
  name: string;
  /** Starts sign-in; add ?next=. */
  url: string;
}

export interface SignInMethods {
  company: string;
  /** No admin yet: only the first-run form. */
  setup: boolean;
  /** Who may sign in with a password; admins always may. */
  password: "all" | "admins";
  /** In the order to show them: OIDC, then Feishu. */
  providers: SignInMethod[];
  autoRedirect: boolean;
}
