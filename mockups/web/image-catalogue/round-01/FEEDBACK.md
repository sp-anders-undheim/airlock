# Feedback — image-catalogue round 01

> Fill in what you like 👍, dislike 👎 and want changed ✏️. Bullet points are fine, and so are rants.
> Mixing is fine too ("A's user table, B's admin detail").

## Overall
- Favourite variant: **A · Console** (dense table first).
- Direction for next round: evolve A; B is dropped.
- Variants for next round: **1** (round 02 = variant A only).

## Variant A · Console
- 👍 Chosen direction: dense table first.
- 👎 The extra information in card footers is too much noise.
- ✏️ See per screen below.

### User catalogue
- ✏️ When the user selects "Start session", open a **modal** instead of the expanding row (drop/slide-down). In the modal, show only the **3 latest approved images**, with an option to expand the list to all tags.
  - *Designer's note:* read in context as the **3 latest approved tags of the picked image** (the modal is for one image), with "show all tags" to expand.
- ✏️ The image list must be **sortable A–Z / Z–A on the image name**.
- ✏️ **Remove the cards view**; only the list remains.
- ✏️ Add a **column chooser** button to show/hide columns: description, tools, default tag, tags, registry. The image name column is always visible and can't be hidden.
- ✏️ Replace the "Start ▸" button that only appears on hover/selection with an **always-visible, icon-only button in a more highlighted (accent) colour** on every row. Clicking it opens the start modal.
- 👎 Cards: the extra information in the card footer is too much noise. (User cards are removed; apply this to the remaining card, the add-image "how users will see it" preview, and generally reduce footer-style secondary metadata.)

### Admin catalogue
- (no specific feedback)

### Add image
- ✏️ The "how users will see it" preview card: drop the noisy footer; make it match the new user list row (or a minimal version of it).

### Registries
- ✏️ The registry **edit window must be a modal** (also for "Add registry") instead of an inline panel under the list. Keep: key, base URL with feed path, auth type (anonymous / basic / token flow), write-only credentials (set / replace), TLS / custom CA, connection test result, config-file (read-only) vs UI-managed.

## Variant B · Master-detail
- **Dropped** in favour of variant A. Not carried into round 02.
- 👍
- 👎
- ✏️

### User catalogue
-

### Admin catalogue
-

### Add image
-

### Registries
-

## Open-question proposals
- Q40 (auto-approve: A = pattern + tracked tags + ignore pattern per image with registry defaults · B = named presets):
- Q41 (auto-deprecate: A = keep newest 4, EOL +30 d · B = keep newest 4 or older than 365 d, EOL +14 d):
- Group field (admin-set vs `airlock.group` label):
- B's "What changed in 2.18" (diff of `airlock.tools` labels):

## Approved?
- [ ] Yes, variant ___ (with tweaks below)
- Tweaks:
