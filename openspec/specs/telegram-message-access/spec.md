# telegram-message-access Specification

## Purpose

Read and discover the Telegram conversations available to the authenticated user while preserving message identity and incremental polling continuity.

## Requirements

### Requirement: Resolve accessible chat identifiers

Chat-scoped tools SHALL accept usernames with or without `@`, `t.me` username links with or without a scheme (including the `telegram.me` and `www.t.me` hosts), public message links, `t.me/s/name` links, private `t.me/c/channel/message` links, and marked numeric IDs represented as strings. Numeric lookup SHALL include main and archived dialogs and obtain the account's access information; resolved access information MAY be reused by marked ID for the rest of the process lifetime. Usernames SHALL be resolved through Telegram on every call, matched case-insensitively, and SHALL NOT be reused from earlier calls, because Telegram can reassign a username to a different chat. Chats returned by `list_dialogs` and `list_folder_dialogs` SHALL be reusable by their marked IDs without another dialog scan. Positive IDs SHALL prefer a matching user and otherwise permit a matching channel fallback. Invite links SHALL fail without joining chats.

#### Scenario: Resolve an archived private channel after restart

- **WHEN** a caller provides the marked ID of an archived private channel after the application restarts
- **THEN** the server resolves it using the account's dialog access information

#### Scenario: Reject an invite link

- **WHEN** a caller provides an invite link
- **THEN** the server returns an error without joining the chat

#### Scenario: Scheme-less link resolves

- **WHEN** a caller provides `t.me/durov` or `https://telegram.me/durov`
- **THEN** the server resolves the same chat as `@durov`

#### Scenario: Repeated numeric lookup reuses access information

- **WHEN** a caller uses the same marked numeric ID in two consecutive tool calls
- **THEN** the second call does not rescan the account's dialog lists

#### Scenario: Repeated username lookup is resolved again

- **WHEN** a caller names the same chat as `@Durov` and later as `t.me/durov`
- **THEN** Telegram's username resolver is called for each of these calls

#### Scenario: Reassigned username targets its new owner

- **WHEN** a username resolved to chat A earlier in the process now belongs to chat B, and a caller reads, marks read, or saves a draft using that username
- **THEN** the call targets chat B, not chat A

#### Scenario: Failed username lookup is retried later

- **WHEN** resolving a username fails and a later call uses the same username
- **THEN** the later call asks Telegram to resolve it again

#### Scenario: Listed dialog resolves without a rescan

- **WHEN** `list_dialogs` or `list_folder_dialogs` returns a chat and a later call uses that chat's marked ID
- **THEN** the later call does not scan the account's dialog lists

### Requirement: Read and search bounded message sets

`read_messages` SHALL select recent messages, `search_messages` SHALL search the specified chat, `get_pinned` SHALL select pinned messages, and `global_search` SHALL search across chats visible to the account. Defaults and caps SHALL follow this table; positive limits above the cap SHALL be clamped. Chat-scoped results SHALL be presented in ascending message-ID order. Global results SHALL include the originating chat title and marked ID. Empty selections SHALL return explanatory text. `read_messages` and `search_messages` SHALL accept an optional `beforeId`; when present, they SHALL select the newest matching messages with IDs strictly lower than `beforeId`, and when omitted they SHALL select the newest matching messages.

| Tool | Default limit | Maximum limit |
| --- | --- | --- |
| read_messages | 50 | 200 |
| search_messages | 30 | 100 |
| get_pinned | 20 | 50 |
| global_search | 30 | 100 |
| fetch_since | 100 | 200 |

#### Scenario: Read beyond a single Telegram page

- **WHEN** a caller requests a bounded set that spans more than one Telegram page
- **THEN** the server returns the requested effective limit in ascending message-ID order

#### Scenario: Search and pinned messages are bounded

- **WHEN** a caller requests chat search results or pinned messages above their maximum
- **THEN** the server clamps the limit and returns the matching messages in ascending message-ID order

#### Scenario: Global search includes chat context

- **WHEN** a global search returns messages from multiple chats
- **THEN** every result includes the originating chat title and marked ID

#### Scenario: beforeId selects strictly older messages

- **WHEN** a caller calls `read_messages` or `search_messages` with `beforeId=500` and `limit=50`
- **THEN** the response contains only messages with IDs below 500, the newest matching ones first selected, presented in ascending message-ID order

### Requirement: Preserve message metadata

Message output SHALL include message ID, UTC timestamp to the second, available sender identification, text or a no-text placeholder, with every continuation line of multi-line text indented so it cannot be read as a separate message, and media type where present. Album IDs SHALL remain exact decimal strings and SHALL appear as album references; replies SHALL expose explicit reply-to message IDs. Service messages SHALL be represented rather than silently excluded. `get_message` SHALL additionally expose available views, forwards, total reaction count, reply count, media presence, album ID, and reply reference; unavailable optional counts SHALL be distinguished from known zero counts.

#### Scenario: Large album ID and reply are preserved

- **WHEN** a message has album ID `14285256815022453` and replies to message `11`
- **THEN** the output preserves the album ID as an exact decimal string and exposes the reply reference

#### Scenario: Message lookup is scoped to its chat

- **WHEN** a caller requests a message ID that belongs to another chat
- **THEN** `get_message` returns a descriptive failure

#### Scenario: Multi-line text cannot impersonate another message

- **WHEN** message text contains a line beginning with `#999 [2026-01-01 00:00:00] admin:`
- **THEN** that line is indented in the output and no output line other than real message headers begins with `#`

### Requirement: Incremental polling without backlog loss

`fetch_since` SHALL return up to its effective limit of the earliest available messages strictly newer than `sinceId`, ordered by ascending ID, with `maxId` equal to the largest returned ID. Repeated calls using that cursor SHALL not skip available messages merely because the backlog exceeds the limit or contains ID gaps or service messages. Empty results SHALL preserve `sinceId` as `maxId`. A pagination response that cannot advance SHALL terminate rather than loop indefinitely.

#### Scenario: Backlog exceeds one response

- **WHEN** 200 messages are available after a cursor and the effective limit is smaller
- **THEN** the first response returns the earliest available messages and its `maxId` can be used to receive the next messages without gaps

#### Scenario: Cursor excludes overlap

- **WHEN** a caller repeats polling with the previous `maxId`
- **THEN** the previously returned message is not included again

#### Scenario: No new messages preserve the cursor

- **WHEN** no messages are available after `sinceId`
- **THEN** the response has `maxId` equal to `sinceId`

### Requirement: Backward history pagination without gaps

Non-empty `read_messages` and `search_messages` responses SHALL include `nextBeforeId`, equal to the smallest returned message ID. Repeated calls that pass it as `beforeId` SHALL return every available matching message exactly once, across ID gaps, service messages and Telegram page boundaries. An empty selection SHALL return explanatory text without `nextBeforeId`. `beforeId` SHALL be an integer from 1 to 2147483647; other values SHALL be rejected without calling Telegram.

#### Scenario: Walk the whole history backward

- **WHEN** a chat has more messages than one response, with ID gaps and service messages, and a caller starts without `beforeId` and repeats with each returned `nextBeforeId` until the response is empty
- **THEN** the concatenated results contain every available message exactly once

#### Scenario: Walk all search hits backward

- **WHEN** a chat search matches more messages than one response and a caller repeats `search_messages` with each returned `nextBeforeId`
- **THEN** every matching message is returned exactly once

#### Scenario: Cursor excludes overlap

- **WHEN** a caller passes the previous `nextBeforeId` as `beforeId`
- **THEN** the message with that ID is not returned again

#### Scenario: Start of history ends pagination

- **WHEN** no messages older than `beforeId` match
- **THEN** the response returns explanatory text and no `nextBeforeId`

#### Scenario: Invalid beforeId is rejected

- **WHEN** a caller passes `beforeId` of 0, a negative number, a non-integer, or a value above 2147483647
- **THEN** the call fails without contacting Telegram

### Requirement: Optional text truncation in message lists

`read_messages`, `search_messages`, `fetch_since`, `get_pinned` and `global_search` SHALL accept an optional integer `maxTextChars` of at least 1. When set, message text longer than `maxTextChars` Unicode code points SHALL be cut to that many code points followed by ` [truncated]`; shorter text and the no-text placeholder SHALL be unchanged. Omission SHALL leave text untruncated. `get_message` SHALL always return full text. Invalid values SHALL be rejected without calling Telegram.

#### Scenario: Long text is truncated with a marker

- **WHEN** a caller calls `read_messages` with `maxTextChars=10` and a message text is `Hello, wonderful world`
- **THEN** that message's text in the output is `Hello, won [truncated]` and its ID, timestamp, sender, media, reply and album references are preserved

#### Scenario: Short text is unchanged

- **WHEN** a caller sets `maxTextChars=10` and a message text has 10 or fewer code points
- **THEN** the text is returned unchanged without a marker

#### Scenario: Characters are counted as code points

- **WHEN** a caller sets `maxTextChars=3` and a message text is `Привет`
- **THEN** the text in the output is `При [truncated]` and remains valid UTF-8

#### Scenario: Omitted limit keeps full text

- **WHEN** a caller omits `maxTextChars`
- **THEN** every message text is returned in full, identical to the output without this parameter

#### Scenario: Truncated lines cannot impersonate messages

- **WHEN** a multi-line text is truncated
- **THEN** its continuation lines remain indented and the marker follows the kept text

#### Scenario: Full text remains available

- **WHEN** a list response shows a message as truncated and the caller calls `get_message` with its ID
- **THEN** `get_message` returns the complete text

#### Scenario: Invalid maxTextChars is rejected

- **WHEN** a caller passes `maxTextChars` of 0, a negative number or a non-integer
- **THEN** the call fails without contacting Telegram

### Requirement: Discover chats and folders

`list_dialogs` SHALL expose chat type, title, available username, unread count, and marked string ID, with default limit 100 and cap 500. `archived=false` or omission SHALL select the main dialog list; `archived=true` SHALL select only archived dialogs. `get_group_info` SHALL expose title, ID, type, available username, description, and member count when available. `list_folders` SHALL expose named custom folders with their integer filter IDs and explicitly included peer counts, where pinned peers count as explicitly included, excluding the built-in default filter. Counts SHALL be labeled as explicitly included peers, not total computed folder membership.

#### Scenario: Archive selection is exclusive

- **WHEN** a caller sets `archived=true`
- **THEN** `list_dialogs` returns only archived dialogs

#### Scenario: Group details are available

- **WHEN** a caller requests information for an accessible group
- **THEN** the response includes its available details and marked ID

#### Scenario: No custom folders

- **WHEN** the account has no named custom folders
- **THEN** `list_folders` returns explanatory text rather than the built-in default filter

#### Scenario: Same-name folders remain selectable

- **WHEN** two custom folders have the same title
- **THEN** `list_folders` exposes their distinct IDs for use with `list_folder_dialogs`

#### Scenario: Pinned folder peers are counted

- **WHEN** a custom folder has two pinned peers and three other explicitly included peers
- **THEN** `list_folders` reports five explicitly included peers for it

### Requirement: List dialogs belonging to a custom folder

`list_folder_dialogs` SHALL select the current account's custom folder by `folderId` and return matching accessible dialogs with chat type, title, available username, unread count, and marked string ID. The default limit SHALL be 100 and positive limits above 500 SHALL be clamped to 500. The limit SHALL apply to matching unique dialogs, not scanned candidates. Folder IDs SHALL refer to custom filters, not main/archive selectors.

Regular folders SHALL honor explicit exclusions before explicit inclusions and pinned peers; explicitly included or pinned peers SHALL bypass automatic category and state exclusions. Other peers SHALL match enabled categories (contacts, non-contacts, bots, groups including supergroups, or broadcast channels) and the folder's read, mute, and archive exclusions. Bots SHALL use the bot category independently of contact status. Read exclusion SHALL account for unread counts, manual unread marks, and unread mentions. Mute exclusion SHALL use effective notification settings, including inherited defaults and mute expiry; an unread mention in a non-archived dialog SHALL retain the Telegram mention exception. Installed shared folders SHALL use their included and pinned peers without joining additional chats.

Dialogs SHALL appear at most once. Pinned peers SHALL appear first in folder order, followed by remaining explicit includes in folder order, then automatic matches in main-list order followed by archive-list order. Exact Telegram UI recency ordering across these groups is not required. Empty folders SHALL return explanatory text. Unknown IDs or failures to retrieve or evaluate required membership data SHALL return tool errors rather than successful partial or unfiltered results. Requests SHALL propagate the existing deadline and cancellation and SHALL NOT alter Telegram account state.

#### Scenario: Explicit membership includes pinned and archived chats

- **WHEN** a folder contains a pinned chat, an explicitly included archived channel, and overlapping peer references
- **THEN** the tool returns each accessible member once with its marked ID, including the archived channel even if automatic archived chats are excluded

#### Scenario: Automatic categories and explicit exclusions

- **WHEN** a folder includes groups and broadcasts and explicitly excludes one otherwise matching channel
- **THEN** basic groups, supergroups, and broadcasts qualify while the excluded channel and unrelated users do not

#### Scenario: Read and mute filters use effective state

- **WHEN** automatic membership excludes read and muted chats
- **THEN** read chats and effectively muted chats are omitted, manual unread marks count as unread, and non-archived unread mentions retain the Telegram exception
- **AND** an expired mute is treated as unmuted and a missing per-peer mute override uses the applicable notification default

#### Scenario: Archive exclusion applies to automatic matches

- **WHEN** an archived dialog matches an enabled category without an explicit inclusion
- **THEN** it is included only when the folder does not exclude archived chats

#### Scenario: Installed shared folder is read-only

- **WHEN** the selected folder is an installed shared folder
- **THEN** the tool lists accessible included and pinned dialogs without joining any chats

#### Scenario: Matching continues beyond unrelated pages

- **WHEN** the first Telegram page contains no matching dialogs but later pages do
- **THEN** the tool continues until it reaches the effective matching limit or exhausts the relevant dialog lists

#### Scenario: Default and maximum limits

- **WHEN** the caller omits `limit` or requests `limit=1000`
- **THEN** the tool returns at most 100 or 500 matching dialogs respectively

#### Scenario: Empty and missing folders differ

- **WHEN** an existing folder has no accessible matching dialogs
- **THEN** the tool returns explanatory empty text
- **AND** requesting a deleted or unknown folder instead returns an error suggesting refreshing `list_folders`

#### Scenario: Failure cannot masquerade as an empty folder

- **WHEN** retrieving filters, dialog pages, or required notification settings fails or is cancelled
- **THEN** the tool returns an error without presenting partial membership as success

### Requirement: Identify the current account

`get_me` SHALL return the authenticated account's marked ID, display name (first and last name), and username when one is set. It SHALL NOT return the account's phone number. It SHALL NOT alter Telegram account state, and Telegram failures, deadlines and cancellation SHALL return tool errors.

#### Scenario: Account details are returned

- **WHEN** a caller invokes `get_me` for an account named "Ann Lee" with username `annlee`
- **THEN** the result contains the account's marked ID, "Ann Lee" and `@annlee`
- **AND** it contains no phone number

#### Scenario: Account without username

- **WHEN** the account has no username
- **THEN** the result marks the username as unavailable and still contains the ID and name

### Requirement: Unread-only dialog filtering

`list_dialogs` and `list_folder_dialogs` SHALL accept optional boolean `unreadOnly`. When true, only dialogs with a positive unread count or a manual "marked as unread" flag SHALL be returned, and `limit` SHALL count those matching dialogs, not scanned ones. Omitted or false SHALL keep current results. Existing archive and folder selection, ordering and limits SHALL otherwise apply unchanged.

#### Scenario: Read chats are omitted

- **WHEN** the main list holds chats A (3 unread), B (0 unread) and C (0 unread, marked unread) and a caller invokes `list_dialogs` with `unreadOnly=true`
- **THEN** the result contains A and C but not B

#### Scenario: Limit counts matching dialogs

- **WHEN** the first 100 dialogs are read, later dialogs are unread, and a caller invokes `list_dialogs` with `unreadOnly=true` and `limit=5`
- **THEN** the tool keeps scanning and returns up to 5 unread dialogs

#### Scenario: Archive selection still applies

- **WHEN** a caller invokes `list_dialogs` with `archived=true` and `unreadOnly=true`
- **THEN** only unread archived dialogs are returned

#### Scenario: Folder dialogs filter after membership

- **WHEN** a caller invokes `list_folder_dialogs` with `unreadOnly=true`
- **THEN** only folder members that are unread are returned, in folder order
- **AND** an existing folder without unread members returns explanatory empty text, not an error

#### Scenario: Default behavior is unchanged

- **WHEN** a caller omits `unreadOnly`
- **THEN** read and unread dialogs are listed as before

### Requirement: Show manual unread marks in dialog lists

Each dialog line from `list_dialogs` and `list_folder_dialogs` SHALL indicate when the chat carries a manual "marked as unread" flag, in addition to its unread count.

#### Scenario: Manually marked chat

- **WHEN** a chat has 0 unread messages and is manually marked unread
- **THEN** its dialog line shows 0 unread and the manual unread mark

### Requirement: Read only unread messages of a chat

`read_messages` SHALL accept optional boolean `unreadOnly`. When true, it SHALL return up to its effective limit of the earliest messages with IDs strictly greater than the chat's incoming read cursor, in ascending ID order, with `maxId` equal to the largest returned ID. Default and maximum limits SHALL stay 50 and 200. Omitted or false SHALL keep current `read_messages` results.

#### Scenario: Only messages after the read cursor are returned

- **WHEN** a chat has messages 1 through 15, its read cursor is 12, and a caller invokes `read_messages` with `unreadOnly=true`
- **THEN** the response contains messages 13, 14 and 15 in ascending order and reports `maxId=15`

#### Scenario: Large unread backlog starts with the oldest unread

- **WHEN** a chat has 300 unread messages and a caller invokes `read_messages` with `unreadOnly=true` and `limit=50`
- **THEN** the response contains the 50 oldest unread messages and its `maxId` is the largest of them

#### Scenario: Default behavior is unchanged

- **WHEN** a caller omits `unreadOnly`
- **THEN** `read_messages` selects the newest messages exactly as before

### Requirement: Continue an unread read without gaps

The `maxId` of an unread response SHALL be usable as `fetch_since` `sinceId` to receive the following messages without gaps or overlap. Because reading never moves the read cursor, repeating `read_messages` with `unreadOnly=true` SHALL return the same selection until the caller acknowledges messages with `mark_read`.

#### Scenario: Continue with fetch_since

- **WHEN** an unread response reports `maxId=62` and a caller invokes `fetch_since` with `sinceId=62`
- **THEN** the result starts with the first available message after 62

#### Scenario: Acknowledge and read the next batch

- **WHEN** a caller invokes `mark_read` with `messageId` equal to the previous unread `maxId` and calls `read_messages` with `unreadOnly=true` again
- **THEN** the new response starts after that `maxId`

#### Scenario: Reading unread messages is side-effect free

- **WHEN** a caller invokes `read_messages` with `unreadOnly=true`
- **THEN** the chat's read cursor, unread count and manual unread mark are unchanged

### Requirement: Unread selection edge cases

An unread selection with no messages after the read cursor SHALL return explanatory text without `maxId`, including chats that only carry a manual unread mark. `unreadOnly=true` combined with `beforeId` SHALL be rejected without contacting Telegram. A chat whose read state is unavailable to the account SHALL return a tool error rather than unfiltered history.

#### Scenario: Nothing unread

- **WHEN** a chat's read cursor equals its latest message ID and a caller invokes `read_messages` with `unreadOnly=true`
- **THEN** the tool returns explanatory text stating there are no unread messages and reports no error

#### Scenario: Manual unread mark without unread messages

- **WHEN** a chat has 0 unread messages, is manually marked unread, and a caller invokes `read_messages` with `unreadOnly=true`
- **THEN** the tool returns the no-unread explanatory text

#### Scenario: beforeId conflicts with unreadOnly

- **WHEN** a caller invokes `read_messages` with `unreadOnly=true` and `beforeId=500`
- **THEN** the call fails without contacting Telegram

#### Scenario: Read state unavailable

- **WHEN** a caller requests unread messages of a public channel the account has no dialog with
- **THEN** the tool returns an error and no messages

### Requirement: Hide Telegram service notification text

Messages in the chat with Telegram's official service account (user ID `777000`), which delivers login codes, SHALL have their text replaced by a fixed placeholder in every message result: chat reads, search, global search, pinned messages, polling and `get_message`. The placeholder counts as message text, so `maxTextChars` may truncate it. Message ID, date and media type SHALL still be reported, and global search SHALL still report the chat.

#### Scenario: Login code is not returned by a chat read

- **WHEN** a caller reads messages from the chat with user `777000` and a message contains `Login code: 12345`
- **THEN** the result shows the placeholder instead of the text and does not contain `12345`

#### Scenario: Login code is not returned by global search

- **WHEN** a caller runs `global_search` for `Login code` and a matching message comes from the chat with user `777000`
- **THEN** that result shows the placeholder instead of the message text

#### Scenario: Login code is not returned by direct lookup

- **WHEN** a caller calls `get_message` for a message in the chat with user `777000`
- **THEN** the result shows the placeholder instead of the message text and still includes the message ID and date

#### Scenario: Other chats are unaffected

- **WHEN** a caller reads a message containing `Login code: 12345` from any other chat
- **THEN** the text is returned unchanged

### Requirement: Explain empty dialog lists

When `list_dialogs` selects no dialogs, it SHALL return explanatory empty text in the same style as `list_folder_dialogs`, not a bare zero-count header. An empty selection SHALL remain a successful result, distinguishable from an error.

#### Scenario: Empty main list

- **WHEN** the account's main dialog list is empty and a caller invokes `list_dialogs`
- **THEN** the tool returns explanatory empty text consistent with the folder tool's empty result
- **AND** the result is a success, not an error

#### Scenario: Empty archived list

- **WHEN** a caller invokes `list_dialogs` with `archived=true` and no archived dialogs exist
- **THEN** the tool returns the same style of explanatory empty text
