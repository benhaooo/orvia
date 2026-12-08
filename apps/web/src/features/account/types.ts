export interface Profile {
  email: string | null;
  hasPassword: boolean;
  /** 该成员曾经用于登录的 SSO 提供方按钮名称列表。 */
  sso: string[];
  feishu: {
    /** 企业已接入飞书，此时展示关联入口才有意义。 */
    available: boolean;
    linked: boolean;
    /** 管理员已开启将文件保存到飞书云盘的功能。 */
    saveToDrive: boolean;
  };
}
