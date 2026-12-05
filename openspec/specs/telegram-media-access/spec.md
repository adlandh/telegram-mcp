# telegram-media-access Specification

## Purpose

Inspect Telegram message media and safely save full files or lightweight previews within a configurable local download directory.

## Requirements

### Requirement: Inspect media without downloading

`get_media_info` SHALL describe available media type, MIME type, size, duration, filename, and downloadability without fetching the file payload. Supported downloadable categories SHALL include photos, documents, images, videos, audio, and voice messages. A message without media SHALL produce an explanatory result; unsupported media and self-destructing media SHALL NOT be described as downloadable.

#### Scenario: Video metadata does not download the video

- **WHEN** a caller requests media information for a video message
- **THEN** the response describes its metadata without downloading its payload

#### Scenario: Self-destructing photo is not downloadable

- **WHEN** a caller requests media information for a photo sent with a self-destruct timer
- **THEN** the response describes it as not downloadable

### Requirement: Bounded full-media downloads

`download_media` SHALL save supported media under `TELEGRAM_DOWNLOAD_DIR` and return its path and actual size. `TELEGRAM_MAX_DOWNLOAD_MB` SHALL be a ceiling: a positive `maxMB` SHALL apply only when it lowers the effective limit for that call, and an omitted or zero `maxMB` SHALL use the configured limit. Only a configured limit of zero SHALL mean unlimited; callers SHALL NOT be able to raise or disable the configured limit. A nonzero limit SHALL be enforced both against available size metadata before transfer and against bytes actually written. Files stored in a Telegram data center different from the account's current data center SHALL be fetched from the appropriate location.

#### Scenario: Default size limit rejects oversized media

- **WHEN** a message reports a 201 MiB payload and the configured default limit is 200 MiB
- **THEN** the server rejects the download before transfer

#### Scenario: Actual payload size exceeds metadata

- **WHEN** a transfer writes more bytes than its reported metadata size and exceeds the effective limit
- **THEN** the server removes the partial file and returns an error

#### Scenario: Caller cannot raise the configured limit

- **WHEN** the configured limit is 200 MiB and a caller sets `maxMB=0` or `maxMB=500` for a message reporting a 300 MiB payload
- **THEN** the server rejects the download before transfer

#### Scenario: Caller can lower the configured limit

- **WHEN** the configured limit is 200 MiB and a caller sets `maxMB=10` for a message reporting a 50 MiB payload
- **THEN** the server rejects the download before transfer

#### Scenario: Unlimited per-call download remains cancellable

- **WHEN** `TELEGRAM_MAX_DOWNLOAD_MB=0` and the caller omits `maxMB`
- **THEN** the size limit is disabled for that call while request deadlines still apply

### Requirement: Lightweight thumbnails

`get_thumbnail` SHALL save only a preview rather than the full media payload. It SHALL select the largest available raster preview with both dimensions at most 320 pixels, falling back to an embedded stripped thumbnail when no such raster exists. Embedded cached or stripped previews SHALL be handled without a full-file download. If no suitable preview exists, the tool SHALL report an error. The configured size limit SHALL apply to preview bytes, not the original file size.

#### Scenario: Large video uses a small preview

- **WHEN** a 1 GiB video has an 18 KiB suitable preview
- **THEN** `get_thumbnail` saves the preview without transferring the full video

#### Scenario: Preview is unavailable

- **WHEN** no suitable preview exists
- **THEN** `get_thumbnail` returns an error without transferring the full file

### Requirement: Inline thumbnail images

`view_thumbnail` SHALL return the same preview that `get_thumbnail` would select, as MCP image content with base64 data and a MIME type detected from the preview bytes, plus one text block that states the MIME type and size. It SHALL NOT create files. The configured size limit SHALL apply to the preview bytes. If no suitable preview exists, the tool SHALL return an error.

#### Scenario: Remote client receives preview bytes

- **WHEN** an MCP client calls `view_thumbnail` for a video message that has an 18 KiB JPEG preview
- **THEN** the result contains image content with MIME type `image/jpeg` and the preview bytes
- **AND** the full video is not transferred and no file is created in `TELEGRAM_DOWNLOAD_DIR`

#### Scenario: Stripped thumbnail is returned inline

- **WHEN** a message has only an embedded stripped thumbnail
- **THEN** `view_thumbnail` returns the expanded JPEG as image content without a network transfer

#### Scenario: Inline preview is unavailable

- **WHEN** no suitable preview exists
- **THEN** `view_thumbnail` returns an error and no image content

#### Scenario: Inline preview exceeds the configured limit

- **WHEN** the preview is larger than the configured `TELEGRAM_MAX_DOWNLOAD_MB` limit
- **THEN** `view_thumbnail` returns an error and no image content

#### Scenario: File-based thumbnail stays compatible

- **WHEN** a client calls `get_thumbnail` for the same message
- **THEN** it still saves a file and returns its server path and size as text

### Requirement: Respect protected content

`download_media`, `get_thumbnail` and `view_thumbnail` SHALL reject media when the resolved chat or target message restricts saving with a no-forward flag, when a private chat has content protection enabled by either participant, or when the media has a self-destruct timer. If a private chat's protection state cannot be read, the export SHALL fail. Missing messages, unavailable media, and unsupported payload types SHALL yield descriptive failures rather than successful empty files or empty images.

#### Scenario: Protected channel media is not saved

- **WHEN** media belongs to a protected channel or message
- **THEN** neither download tool creates a file

#### Scenario: Protected channel preview is not returned inline

- **WHEN** media belongs to a protected channel or message
- **THEN** `view_thumbnail` returns an error and no image content

#### Scenario: Protected private chat media is not exported

- **WHEN** either participant has enabled content protection for a private chat, and a message in it has media but no no-forward flag of its own
- **THEN** `download_media`, `get_thumbnail` and `view_thumbnail` return an error and create no file or image

#### Scenario: Unknown private chat protection fails closed

- **WHEN** the server cannot read a private chat's protection state while exporting its media
- **THEN** the export returns an error and creates no file or image

#### Scenario: Self-destructing media is not exported

- **WHEN** a photo or document has a self-destruct timer and no no-forward flag
- **THEN** `download_media`, `get_thumbnail` and `view_thumbnail` return an error and create no file or image

### Requirement: Private and isolated local files

Downloads SHALL sanitize untrusted filename components, stay inside the configured directory, create unique owner-only 0600 files, and not overwrite earlier downloads with the same source name. When a sanitized name is shortened, the original file extension SHALL be preserved. Newly created download directories SHALL use permissions 0700. Successful results SHALL reference completed files; failed transfers SHALL remove partial files during normal error handling.

#### Scenario: Repeated unsafe filename creates separate private files

- **WHEN** two downloads use the same unsafe source filename
- **THEN** the server saves distinct sanitized files with 0600 permissions

#### Scenario: Interrupted transfer removes partial file

- **WHEN** a transfer is interrupted
- **THEN** its partial file is removed during normal error handling

#### Scenario: Long filename keeps its extension

- **WHEN** a document named with 80 characters and ending in `.pdf` is downloaded
- **THEN** the saved filename is shortened and still ends in `.pdf`

### Requirement: Complete document downloads

A full `download_media` of a document SHALL succeed only when the bytes written equal the document's reported size. A shorter or longer transfer SHALL return an error, SHALL NOT report a saved path, and SHALL remove the partial file. Thumbnails and photos SHALL NOT be subject to this check, because their size metadata is not an exact byte count.

#### Scenario: Truncated document is rejected

- **WHEN** a document reports 10 bytes and Telegram ends the transfer after 5 bytes
- **THEN** the server returns an error, reports no saved path, and leaves no file in the download directory

#### Scenario: Complete document is saved

- **WHEN** a document reports 5 bytes and the transfer writes exactly 5 bytes
- **THEN** the server saves the file and reports its path and 5-byte size

#### Scenario: Thumbnail is not checked against the document size

- **WHEN** `get_thumbnail` saves a document preview whose bytes differ from the full document's reported size
- **THEN** the preview is saved successfully

### Requirement: Preview transfer completeness

When a preview's exact byte size is known from its size metadata, `get_thumbnail` and `view_thumbnail` SHALL verify that the transfer delivered exactly that many bytes. A short or overlong transfer SHALL fail: `get_thumbnail` SHALL remove the partial file and return an error, and `view_thumbnail` SHALL return an error without image content. Previews whose metadata gives only an upper-bound byte count, and previews served from embedded inline data, SHALL NOT be rejected for byte-count variance.

#### Scenario: Truncated thumbnail file fails and is cleaned up

- **WHEN** a preview with a known exact size of 18000 bytes transfers only 9000 bytes before the stream ends
- **THEN** `get_thumbnail` returns an error reporting the incomplete transfer
- **AND** no partial file remains in the download directory

#### Scenario: Truncated inline preview returns no image

- **WHEN** the same short transfer happens during `view_thumbnail`
- **THEN** the tool returns an error and no image content

#### Scenario: Overlong exact-size preview fails

- **WHEN** a preview with a known exact size of 3 bytes transfers 5 bytes
- **THEN** `get_thumbnail` returns an error and leaves no file
- **AND** `view_thumbnail` returns an error without image content

#### Scenario: Upper-bound preview size is not treated as exact

- **WHEN** a preview's size metadata reports an upper-bound byte count and the transfer delivers fewer bytes than that bound
- **THEN** the preview is accepted without a completeness error

#### Scenario: Embedded previews are unaffected

- **WHEN** a preview is served from embedded cached or stripped thumbnail data
- **THEN** it is returned without a network transfer and without a completeness error
