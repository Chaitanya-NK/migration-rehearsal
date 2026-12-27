import type { Role } from "@rehearsal/api-client";

export const roles: { value: Role; label: string }[] = [
  { value: "owner", label: "Owner" },
  { value: "member", label: "Member" },
  { value: "viewer", label: "Viewer" },
];

export const roleName = (role: Role) => roles.find((r) => r.value === role)?.label ?? role;
