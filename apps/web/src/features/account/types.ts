export interface Profile {
  email: string | null;
  hasPassword: boolean;
  /** Button names of the single sign-on providers this person has signed in through. */
  sso: string[];
  feishu: {
    /** The company uses Feishu, so linking means something. */
    available: boolean;
    linked: boolean;
    /** The admin turned on saving files to Feishu. */
    saveToDrive: boolean;
  };
}
