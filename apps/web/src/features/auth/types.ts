export interface Me {
  id: string;
  name: string;
  avatarUrl: string | null;
  role: "admin" | "member";
}
