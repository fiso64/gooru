# Changelog

<!-- Only include what an end user would care about, not every tiny change. Keep entries short. -->

## [Unreleased]

### Added

- Renaming a tag to one that already exists merges the two, after asking first. On the command line, use `gooru renametag --merge`.
- Tags can end in `!` or `-`, as in `k-on!`, and searches take most punctuation such as `what?` without quotes.

### Fixed

- In the tile grid, the up and down keys no longer skip a row, and the keyboard cursor is visible on white pictures.
- Saved searches follow when a tag is renamed.
- Reverse image search no longer sends a garbled picture from browsers that block reading canvases.
- In the viewer for uploads, the tag input keeps the focus when you go to another file with the arrow keys.

## [0.4.0]

### Added

- **Immersive viewer** under Settings, in **Viewer**, fills the window around a file and has glass panels and controls. It is off by default. **Immersive background** continues the picture beyond its edges or shows a blurred copy of it, and **Immersive fullscreen** sets whether fullscreen looks the same or stays black. `i` in the viewer switches between the backgrounds and off.

### Changed

- The arrows in the viewer only show when the pointer is close to that side.
- In protected mode, the name, default tags and added time of upload folders can be changed under Settings. Adding, moving and removing folders still needs the config file.
- In protected mode, formats that only ImageMagick can read, such as ICO and PSD, no longer get a thumbnail, because it can write decrypted pictures to temporary files.
- On NixOS, instances in protected mode no longer use swap, which would put decrypted media on disk. The encryption document says how to do the same on Debian and Ubuntu.

### Fixed

- In protected mode, a crash of Gooru or ffmpeg no longer lets the system save decrypted media to disk (not on Windows).
- BMP pictures get thumbnails in the portable builds.

## [0.3.0]

### Added

- Smart search finds photos, GIFs, videos and comics by a description such as "red car at night", and **Find similar** finds files that look like the one you picked. It runs entirely on your server and needs a 1.4 GB download once. Turn it on from the search bar or under Settings, in **Library**.
- **Unlisted namespaces** under Settings, in **Library**, keeps tags such as links out of completions and the Tags page. Searching for them still works. It starts with `url`.

### Changed

- `d` focuses the search bar when no file is selected, and `p` opens the settings.
- Opening files in the viewer and moving between them, or between comic pages, is much faster, above all for large files and on slow connections.
- When the connection to the server drops, the viewer keeps showing the thumbnail and loads the file once the server answers again.
- Typing `-` before a tag or group that is already in the search bar excludes it.
- The Jobs page shows what background jobs are doing and how far they are. Canceled ones stay stopped until you start them again.
- Importing a Danbooru or Gelbooru post tags it with `source:danbooru` or `source:gelbooru`, and its link is now a `url:` tag instead of a `source:` tag. Links already saved as `source:` tags are not changed.

### Fixed

- Thumbnails of photos taken with a turned camera are no longer sideways.
- With encryption on, unencrypted thumbnails, names of uploaded files and leftovers of interrupted uploads no longer end up on disk.
- Other users of the computer can no longer read a video while its thumbnail is made, or query and change a `gooru mount`.
- Excluded tags, such as `-cat`, are completed like other tags.
- Mistakes in a search are reported right away instead of after several seconds.
- Background jobs no longer hang after a quick restart of the server.
- `gooru count` and `gooru exists` work with a whole namespace, such as `artist:*`.

## [0.2.0]

### Added

- The Upload page marks staged files that are **Already in library** or staged twice, before anything is uploaded, and shows the tags the library has for them. **Remove duplicates** takes them out of the list. Uploading one only changes its tags; the file is not sent again.
- Files in an upload folder can be replaced from the viewer with **Replace file**. The file keeps its tags and its place in the library; the old version is not kept.
- Text files up to 1 MB can be edited in the viewer with **Edit text** or `e`. Markdown is highlighted while it is edited.
- Text and Markdown files open in the viewer, and the library shows the start of their text, formatted for Markdown. They have their own kind, `type:text`. Markdown is formatted; pictures it links to on other sites are shown as links, so opening a file never contacts them.
- Videos with sound have a volume button in the viewer. It mutes on a click or with `m`, and shows a slider above it. The volume stays the same for the next files.
- A **View** button in the library changes the grid's layout, thumbnail size, paging and hover playback for the browser session, or for good with **Set as default**. It replaces the Infinite/Paged switch, whose choice was remembered per browser.
- The viewer can search for a picture with SauceNAO, IQDB, Google Lens, Bing or Yandex, and open custom links with a file's name or tags filled in. While reading a comic, it searches for the open page. Both are off until set up under Settings, in **Viewer**.
- Links to Danbooru and Gelbooru posts can be pasted too. Gooru downloads the original file and fills in the post's tags; **Tags from booru posts** under Settings decides which kinds.
- Links to images, videos, audio and comics can be pasted with Ctrl+V anywhere, or with **Paste URL** on the Upload page. Gooru downloads them so they can be viewed and tagged before they are uploaded.
- Tags can be renamed and hidden from the Tags page.
- The search box supports alternatives and groups, such as `(cat | dog) -video`, with highlighting and completion inside them.
- Settings can be changed in the web interface. `server.settings_policy` decides whether they or the config file win (`prefer_ui`, `prefer_config`, `config_only`).

### Changed

- Large libraries are faster: searches with several tags, `type:` or exclusions, deleting files, renaming tags, tag suggestions, the Tags page, and uploads with many files or tags. The database is updated once at the next start.
- Moving between files in the viewer is faster, above all backwards and in protected mode, and so is sorting by kind. Generating many previews at once needs less memory.
- The server sends the web interface compressed.
- **Hidden tags** and the default tags of upload folders under Settings suggest tags while typing.
- Audio and other files without a preview show an icon in the library instead of a broken picture.
- The sidebar lists text files and other files under **Kinds** when the library has any, like comics.
- In fullscreen, the seekbar of videos and comics and the **Read comic** button turn with the picture when it is rotated.
- The comic font style shows buttons, navigation, headings and setting names in bold.
- Editing a saved search shows its name and its search. Renaming one no longer replaces its search with the current one, and searches that use it through `@saved:` follow the new name.
- Opening a saved search applies the sort order it was saved with. Searches saved earlier while sorting by **Added** were stored as sorted by name; edit them to correct that.
- Editing the tags of a single file from the library saves each change immediately, like the viewer does.

### Fixed

- The sidebar shows the full number of tags instead of at most 20.

## [0.1.2]

### Fixed

- Previous/next viewer navigation now traverses the entire filtered library rather than only loaded pages.
- Unmodified grid and viewer shortcuts no longer intercept browser or application shortcuts with extra modifiers, such as Alt+Left and Alt+Right.
- Confirmation and file-tag dialogs wrap long filenames and keep their actions accessible on narrow screens.

## [0.1.1]

### Added

- Named-instance Debian and NixOS administration with `gooru-instance`, dedicated Debian system accounts, and updated service setup instructions.
- Secure persistent default uploads for managed and standalone installations.
- FFmpeg as an explicit runtime dependency of native Debian packages.

### Fixed

- Fullscreen viewer modal and keyboard behavior, adjacent preview after removing media, and tag suggestion navigation.
- Debian, first-run, and stable NixOS deployment documentation.

## [0.1.0]

### Added

- Initial media library release with web browsing, tagging, search, uploads, and a standalone CLI.
