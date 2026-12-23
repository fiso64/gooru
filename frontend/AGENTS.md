# Web interface

A new page must look like it was always part of Gooru. Working is not enough: a page that works but looks bad is not finished.

## Before building

- Open the closest existing page (Upload and Jobs are good references) and reuse its structure. If the task names another app as inspiration, take the idea, not its layout.
- Decide what the page is for and put that first. Do not open on an empty or nearly empty view.

## Building blocks

- Colors, radii and fonts come from the variables in `src/lib/styles/tokens.css`. Shared classes are in `components.css`: `.page`, `.page-header`, `.g-card`, `.g-btn`, `.g-input`, `.seg`, `.g-tag`, `.field-row`. Add a new one only if none of these fits.
- Content sits in one column inside `.page`. The app has one sidebar; do not add a second menu.
- Related rows share one `.g-card` with a border between them. Do not give each its own card.
- Two to five fixed choices: `.seg`, not a dropdown. On/off: a switch. A bounded size: a slider with a number field.
- An input that takes tags has completions. Use `TagListInput` for a list of tags and `TagAutocompleteInput` for a single input; both get suggestions from `utils/tagSuggestions.ts`. If they cannot do what you need, extend them instead of writing a plain input or a second version. The one exception is a name that must not exist yet, as when renaming a tag.
- One `.g-btn-primary` per view at most. The accent color marks what is selected or primary, nothing else.
- An icon shows what the button does. No sparkles or stars for "smart" features. Leave the icon out where a label says it already.
- Controls in a list share their right edge; labels share their left edge.

## Text

- Sentence case, plain words, no internal names. Leave out a description that only repeats the label.
- Show state such as errors, resets or pending restarts only where and when it applies.

## Before calling it done

Take one screenshot at 1600 px wide of the default theme and view it at full size, not in a contact sheet, next to an existing page. Then check a booru theme and 390 px width. Look for empty areas, uneven edges, dim text, wrapping and controls that are too large. Fix what you see, once, and move on.
