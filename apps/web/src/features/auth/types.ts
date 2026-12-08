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
  /** 登录按钮文案。 */
  name: string;
  /** 发起登录的入口地址，可拼接 ?next= 参数。 */
  url: string;
}

export interface SignInMethods {
  company: string;
  /** 尚未创建管理员：仅显示初始化表单。 */
  setup: boolean;
  /** 允许使用密码登录的用户范围；管理员始终可用。 */
  password: "all" | "admins";
  /** 按展示顺序排列的登录方式：OIDC 在前，飞书在后。 */
  providers: SignInMethod[];
  autoRedirect: boolean;
}
