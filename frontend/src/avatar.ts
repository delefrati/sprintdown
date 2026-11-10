// Owners' avatars: initials on a coloured circle, or a picture from the
// board's avatar_url setting (see design.md, Configuration).

// COLOURS is how many avatar colours style.css has, .avatar.c0 to .c11.
export const COLOURS = 12;

// initials are one or two letters for a name or a handle: the first letters
// of its first two parts, such as "AS" for Alice Smith or "AL" for al-lee, or
// the first letter of one part. A letter is a whole character, never half of
// one, so a name that starts with an emoji keeps it.
export function initials(owner: string): string {
  const parts = owner.split(/[-_.\s]+/).filter(Boolean);
  const first = (part: string | undefined) => [...(part ?? "?")][0]!;
  const letters = parts.length > 1 ? first(parts[0]) + first(parts[1]) : first(parts[0]);
  return letters.toUpperCase();
}

// colour is the avatar's colour class for a handle. It comes from the handle,
// so each person always gets the same one.
export function colour(owner: string): string {
  let h = 0;
  for (const c of owner) h = (h * 31 + c.codePointAt(0)!) >>> 0;
  return "c" + (h % COLOURS);
}

// avatarURL is the picture for owner from the avatar_url template, with the
// handle in place of {owner}, or "" without a template.
export function avatarURL(template: string | undefined, owner: string): string {
  return template ? template.replaceAll("{owner}", encodeURIComponent(owner)) : "";
}
