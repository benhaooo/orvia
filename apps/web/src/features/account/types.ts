export interface Profile {
  email: string | null;
  hasPassword: boolean;
  /** 登录页上单点登录按钮的文字；没有关联单点登录时为 null。 */
  sso: string | null;
  feishu: {
    /** 企业已接入飞书，此时展示关联入口才有意义。 */
    available: boolean;
    linked: boolean;
    /** 管理员已开启将文件保存到飞书云盘的功能。 */
    saveToDrive: boolean;
  };
}
