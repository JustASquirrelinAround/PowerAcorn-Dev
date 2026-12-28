# Interface design and product language

## Home and small-office design brief

A person on their private LAN should be able to protect a NAS or router without learning how NUT or SSH works. Simplicity is a safety feature. Do not add a security step unless the realistic LAN attack it prevents justifies the effort. This brief supersedes conflicting audits.

Keep Shutdown to **This server** and **Other devices**. Put the device, UPS, threshold and **Automatic shutdown** switch together. Pair the switch with On, Off or Unknown text. Use **Server protection** for native NUT shutdown of this server. The device switch already communicates its state without another indicator. Confirm enabling and changes to an active address, login or command with the administrator password. Keep the switch on for edits and announce any switch turned off. Offer editable Synology, UniFi and generic Linux commands. Show and save the first SSH fingerprint, warn and block if it changes. Never reveal stored passwords.

**Test connection** checks login and permissions without running the shutdown command. Separate login success from uncertain permissions. Offer the saved password for sudo as an explicit choice. **Preview** names the UPS and current status, trigger, command, host and username without contacting the device. Use the saved **This device provides the network** checkbox for routers and switches. Never infer this role from the device name. Honor an explicit choice even after a preset change. Show possible loss of access in Preview and before enabling either affected device. Suggest 10% charge for a new UniFi console and preserve custom thresholds. Explain that users should enable “turn on when power returns” on each device. For a lost reply show “Shutdown sent, couldn't confirm”. Continue normally on future outages.

Keep **Test shutdown…** visually separate from the read-only buttons. Show the device name, SSH account, address, port and saved command before asking for the administrator password. Explain that the device may turn off immediately, including when automatic shutdown is off. Warn about losing network access on a router. Only offer **Shut down now** on verified utility power. After submission, distinguish an acknowledged command from actual power loss and never offer an automatic retry.

Keep test modes, rehearsals, maintenance, background watches, scenario tools, current-reading checks, power-on plans, redundant power, shutdown estimates and arming workflows out of the interface. Show useful next steps inline. Use the same device order on phones and desktops.

## Identity
PowerAcorn must have its own recognizable visual identity, designed around UPS operations rather than copied from another monitoring product, admin template or AI-generated dashboard. Reference other products only to understand usability conventions; do not reproduce their layouts, branding or distinctive visual treatments. Familiar controls and accessibility conventions are encouraged. Develop a cohesive visual system for typography, spacing, color, icons, charts and interaction states before expanding the UI. Keep branding restrained and appropriate for infrastructure management. A subtle acorn or power motif is optional; final palette and logo remain open.

## Visual direction
- Avoid generic AI dashboard patterns: gratuitous gradients, glass effects, glowing borders, excessive rounded cards, pill badges everywhere, decorative icons, oversized headings, empty hero sections and repeated identical grid layouts.
- Choose layout based on the operator's task. Prioritize power state, data freshness, battery runtime and pending actions. Use tables, compact status rows, charts or panels where each serves a purpose.
- Build consistent responsive layouts for desktop, tablet and phone, with light and dark themes, accessible contrast, visible keyboard focus and reduced-motion support. Never rely on color alone for critical state.
- Design loading, empty, offline, stale, error, permission-denied and recovery states intentionally. Clearly distinguish simulation from live equipment. Do not trade operational clarity or safety for originality.
- Serve Nunito Sans locally on the website, sign-in page and dashboard. Use the variable Latin font with a system fallback, tabular numerals for changing readings and monospace for commands and identifiers. The dashboard must work without an internet connection.

## Product language
Write like a human maintaining a professional Linux administration tool. Use short, natural, specific wording in navigation, labels, setup instructions, notifications, confirmations, errors, documentation and installer output. Avoid AI-style filler, marketing hype, buzzwords, excessive adjectives, repetitive explanations, unnecessary em dashes, forced enthusiasm, emojis and vague reassurance. Do not describe functionality as seamless, effortless, intelligent or powerful without a concrete reason. Prefer established NUT and Linux terminology where accurate, explaining unfamiliar concepts only when useful.

Examples:
- "Add UPS" instead of "Let's get your power protection journey started."
- "Connection lost. Waiting for fresh UPS readings." instead of "Oops! We ran into a little hiccup."
- "Shutdown command sent" instead of "Device safely shut down" when the outcome is unverified.
- "Save settings" instead of "Unlock your optimized configuration."

Destructive confirmations must identify the actual device, operation, consequences and whether an action is reversible. Never soften or hide critical safety information for brevity.

Use **display name** for the name shown in PowerAcorn and **NUT identifier** for the name used by Network UPS Tools and its clients. Under **Add a UPS**, offer USB setup and **Remember these UPS devices**. Remembering a device saves its details without changing NUT. Call the filtered list of recorded events **Recent alerts**.

Put the setting’s purpose, limits, and any consequences next to its control. Associate field guidance with its control for screen readers. Use accessible expandable help for supplementary terms, examples, and commands. Keep warnings about restores, configuration changes, and revoked access visible before confirmation. State when PowerAcorn will retry and distinguish last-loaded results from current readings. Keep raw upstream errors and parsing details out of the browser. Mark deliberate PowerAcorn API messages so the UI can show them alongside action-specific fallbacks.

## Review and acceptance
For each substantial interface change, inspect the rendered pages at multiple viewport sizes and both themes, including realistic data and failure states. Review typography, spacing, hierarchy, consistency, accessibility and wording. Remove generic template patterns and unnecessary copy. Preserve working behavior and security controls. Record visual checks performed and any limitations; do not claim browser testing unless performed. The goal is a distinctive, professionally designed application, not novelty at the expense of usability.

## Foundation monitor

A pine header identifies the application and local workspace. The selected device panel describes its power source in plain language and calls out conditions such as low battery, overload, and an active alarm. Battery charge, estimated runtime, and output load lead the panel. Compact rows group additional reported values by input, output, and battery. The NUT status disclosure pairs each recognized code with its meaning. The device disclosure shows the NUT identifier, hardware details, and the last reported self-test when available. With one UPS, show the readings at full width. When several devices report, show the selector beside the readings on desktop and above them on narrow screens. When one UPS driver stops reporting, keep that UPS in the selector, explain the cause and withhold its readings. During a full NUT communication loss, withdraw the selector and retain the last successful sample time.

On the monitor, give estimated runtime a bar alongside battery charge and load. Reserve space for the label so the bars stay in place when power changes. Show the reference only on battery. Label it **27 min before outage**, for example, with a short, high-contrast line at the frozen estimate. Expand the bar to fit higher live estimates and active runtime limits. Keep the expanded scale as the battery drains while the same UPS stays selected. When no reference is available, start the scale at 15 minutes and double it as needed. During an outage, label that fallback **Scale ends at 30 min** for a 30-minute scale. Explain which value is shown in the runtime help. If truncating seconds would make a reading above a trigger look equal to it, show the distinction, such as **>5 min** for 5 minutes and 1 second.

For a signed-in administrator, mark enabled SSH shutdown thresholds on the charge and runtime bars. For up to three devices per bar, connect each amber mark to its label with a 2 px line. Stack the metrics when the card is 38 rem wide or narrower so the lines and names have room. Put the highest limit first so the rows follow the order in which falling runtime or charge reaches them. Keep the lines separate when names wrap. Aim at the first line of a wrapped name. Wrap names between words and keep the limit and unit together. Combine marks less than 12 pixels apart into one band. Use one connector for the band and give each device its own line with the exact limit and unit. If a word cannot fit beside its line or the bar has four or more devices, keep the marks, replace the connectors and names with a count and range, and list all those devices under **Automatic shutdown**. Restore labels when they fit again. Count devices before merging marks. Show a shared limit once when all the limits match. Give screen readers the same limits and explain what the runtime mark represents. List time on battery and the UPS low battery signal under **Automatic shutdown**. If a reading is missing, hide that bar and list its rules there too. Hide the section when all names are visible on the bars. If some names appear on a bar, identify the count in the heading as the total across all triggers. Use “6 total” on narrow screens. The thresholds describe settings, not a countdown or proof that a device has shut down. Keep private device names and triggers off guest monitors.

## Management workspaces

Use six destinations in the installed sidebar and compact **Go to** selector, in order. **UPS monitor**, **History**, **Shutdown**, **UPS devices**, **Alerts** and **Troubleshooting** need no group headings. Highlight the parent page while a tab or setup flow is open. Group server and account controls under **Settings**. Use a pulse icon for Troubleshooting. Keep **Theme** in the header as a shortcut. Show how each preference saves in this browser and warn when storage is blocked. Monitor access switches save immediately. Display the last confirmed state until the server responds. The simulator shares the installed navigation and offers only session data and local preferences.

Place the copyright credit, running version and available source ref below Troubleshooting. Make the author name and the GitHub logo immediately following it one link to the PowerAcorn release repository. Open it in a new tab. Move this information below the main content on compact layouts and signed-out monitors. Keep the copyright year and author link vertically centered together in the footer.

Show the interrupted setup recovery action next to UPS setup and keep Start over separate. In Troubleshooting, distinguish current UPS readings, service reachability, event history availability and the native shutdown monitor’s reported service state.

## React implementation

The monitor, management workspaces, and USB setup are React components served as embedded assets. The HTTPS sign-in page uses the same visual tokens. The monitor distinguishes simulation with a text label, displays the last sample through outages, and records restored communication in the event list. Loading, malformed data, stale data, denied access and expired sessions have distinct messages. Sample management actions stay disabled and policy and configuration previews remain available in the simulator.

Use **UPS devices → Add a UPS** for USB setup. Place **Remember these UPS devices** on that page for existing NUT installations. Keep both actions available without readings. Both flows offer **Back to UPS devices**. During NUT import, offer date and clock formats only when no device has been saved and this browser has no saved format. Keep both controls visible throughout the edit. The USB wizard collects an optional display name and shows troubleshooting on demand and after a driver start failure. Show the display name and NUT identifier together, with power state, battery service and actions on the same row. Stack labelled values on phones.

The signed-out installed view defaults to the read-only UPS monitor, uses numbered device labels, and keeps **Sign in** in the header. When **Settings → Sharing and access → Monitor access** requires sign-in, the signed-out home page shows the sign-in form. **Password and sign-ins** identifies the current browser and offers a sign-out confirmation for other browsers. The password form uses labelled current, new, and confirmation fields and explains that saving ends all sessions.

Give each workspace a bookmarkable address. Browser Back and Forward restore the workspace and keep keyboard focus in the main content. Hash routes select from a fixed workspace list appropriate for the signed-in view or demo.

During a reading gap, show a last-known power label with its observation time when available. Keep that label visually distinct from current telemetry and hide old measurements. Troubleshooting offers **Add a UPS** before the first reading and shows NUT connection help when the NUT data is unavailable.

The optional HTTP monitor uses the same guest layout and retains the **Read only** label. When there are no readings yet, it directs the operator to the HTTPS dashboard for setup. Sharing and access shows the listener status and offers a configuration dialog with address guidance and the consequences of enabling HTTP.

When several USB devices are available, the wizard places the display name beside each selected device. Matching models show the USB port. Returning from review preserves the names by device. The review explains that the group shares one setup and shows each generated NUT identifier after all readings are verified. The start-over screen identifies every affected UPS, explains the monitoring interruption and client changes, and asks for the administrator password at confirmation.

The installed sign-in page puts the local reset command under **Forgot password?** with commands for sudo and root. Security activity distinguishes a reset from the Linux host terminal from a password change in the browser.

The header’s **Theme** menu offers **System**, **Light** and **Dark**. The icon shows the current choice and stands alone on narrow screens. A check mark identifies the selected item. System follows the OS while the page is open. The same choice applies to the sign-in form, monitor, settings, editors and notifications on that origin.

The header’s pine-and-mint power mark also identifies the browser tab. **Remember these UPS devices** shows the current NUT devices as a checklist. Saved devices show current power state only when the corresponding live sample is current.

Offer independent date and clock formats with an immediate example in Preferences, USB setup and first NUT import. Respect the browser locale by default. Show local event times throughout the interface. Battery service dates are calendar days. Preserve machine-readable values and the UTC export format.

Use the same Radix tabs for History and Shutdown. In History, show **Events**, **Outages**, **Readings** and **Shutdowns** in that order. Open Events by default. Keep the active view in the URL and preserve selections when changing tabs. Place the active filters, Refresh and Export CSV directly above the results. Load samples only while Readings is open. Keep the storage period and its Change button below the chart. The browser shows local time and exports the same selection in UTC. The monitor links to the saved journal next to the events observed during the current browser session.

Use two rows of tabs on narrow screens. Pair each shutdown result with the affected device, UPS, time and configured command. Distinguish completion from verified loss of power. Keep **Include beta versions** alongside the daily check switch in About. Each switch saves separately. Explain that the choice applies to `poweracorn -up` and that turning off betas keeps the installed version. Keep manual checks available even when daily checks are off. When only betas exist, tell people waiting for stable versions that none is available yet. Show **Update available** with the version only for signed-in administrators. Open a dialog with both versions, the server command, a root alternative and release notes. Keep driver polling under the UPS row’s Edit menu. Offer UPS matching in the restore dialog before asking for confirmation.

Label power events detected after a reading gap with the last verified time. Outage reports show observed battery and utility times alongside minimum battery readings. Show the cause when a reading gap leaves the duration unknown. Events and Outages share the UPS selection. Event type and Local NUT server apply only to Events. Each tab exports only its own dataset.

Show forced shutdown and output off as the UPS headline when present. The freshness indicator describes when readings arrived. Keep alarm and low-battery labels visible in text, and keep unfamiliar bounded NUT codes available in the status disclosure. Show On, Off or Unknown for each device. Distinguish an unconfirmed command from a confirmed result.

Use arrow keys to navigate the Settings menu and the compact page list. Escape closes the active menu or list and returns focus to its trigger. Use arrow keys to move between Shutdown tabs and Enter or Space to open one.

Show battery charge and load as labelled percentages with a bar only when the UPS reports a value. Keep the actual load visible above 100% even when the bar is full. Explain the runtime estimate on request. Pair loading indicators with a description of what is being checked.

Center editors in the viewport. On short screens, keep the background still and scroll the dialog contents. Keep errors and unsaved input inside the editor. Show progress during a save and return focus to the opener after closing. Give confirmed changes a visible status message naming the action and affected record. Use a dismissible Sonner notification for routine saves, including recent alert filters. Keep failures, next steps for setup, and safety warnings visible in the relevant view.

Device and plan tables open the selected record in a labelled dialog. Add actions open an empty editor. Under **UPS devices**, list charge, last self-test and service dates. Group display name, dates, supported features and removal of saved details under **Edit**. Keep USB removal separate. Return focus to the same row after editing. Label estimates as suggestions when only the installation date is available. Preview the calendar anniversary as the interval changes. Copy it into the editable reminder only on **Use date**. A due review and a UPS replacement warning are separate conditions. Battery edits stay attached to the selected identifier if live devices change. The mapping editor keeps an unavailable selection labelled “last seen”. Use visible buttons for **Choose events**, **Change password**, **Restore from a backup** and per-row USB removal. Reserve expandable rows for short explanations or optional settings. Keep manual refresh for Recent alerts and browser sessions because neither list updates automatically. Explain alert filters and email delivery inside their dialogs. Show **Open Troubleshooting** when server protection fails or cannot be verified. Use the same trigger wording in Preview and the turn-on confirmation.

Troubleshooting shows the managed file comparison when available. Identify changed files in both Troubleshooting and UPS setup. Keep configuration warnings separate from service reachability and native protection status.

On narrow screens, the device inventory, mappings, and preview tables use labelled rows that keep each identifier with its record. They retain their table semantics and column headers. History renders the table or a compact event list with 50 entries per page. Filters and CSV export continue to cover the entire retained set. The desktop and phone layouts use the same colors, type, and power-state language.

An interrupted UPS rename preserves the unsaved draft in its editor. Saving requires current readings for that UPS. Battery service records and device mappings can use identifiers observed earlier in the session during an outage. Live readings still disappear when their source becomes unavailable.

Use short steps with visible progress and Back for device, email and shutdown setup. Preserve ordinary input, validate each step and clear passwords on close.

Keep the SSH account and address visible. On first use display and save the fingerprint automatically. Ask for the device password twice in the SSH connection step. Compare both entries locally. Show “Passwords don’t match” in red and associate the message with the confirmation field. Disable Next until two nonempty entries match, then show “Passwords match”. Skip re-entry when keeping a saved login. Let people show both new entries on this step only. Mask them again on Back or Next. Use one save action. Show the matching guide for an existing command. Use amber for uncertain permission after successful login and put the connection log under **Details**. Warn and block on a changed fingerprint. Never show a saved password. In the login report, explain the result and what to do next. A successful login does not prove the device accepts a shutdown command.

Keep the monitor focused on power, readings and recent events this session. Follow the readings with **NUT status details** and, for administrators, **Device details**. Show signed-in users a compact server protection status with a shortcut to **Shutdown → This server** and a collapsible setup checklist. During a reading gap, keep a direct Troubleshooting action beside the last known states. A normal UPS reading provides no evidence about automatic shutdown. Troubleshooting summarizes the checks performed, distinguishes unknown results from failures and keeps service evidence under **Details**. Keep independent verification instructions in **This server**.

On settings pages, align headings, card edges and related actions within each row. Stack cards when space is limited. The checklist pairs icons with text for completed, pending and review states. Each row opens its related page. Use the selected UPS for connection and battery dates, and the host for shutdown and email. A saved installation or review date counts until the review date arrives in the browser’s local time. Unavailable results never count as complete. **Hide checklist** removes the checklist and its trigger in this browser. Keep the shutdown status and shortcut visible and offer a switch in **Settings → Preferences** to restore the checklist.

Use outlined buttons for secondary actions, including downloads. Keep links for ordinary destinations. Make the name and its outlined **Edit** label a single button. Keep adjacent controls centered and allow groups to wrap on narrow screens.

Align the masthead with the edges of the page, use the same content inset for headings and record columns, and align adjacent settings panels by their top edges. Keep labels with their values when a table becomes a list. Use **Go to** for compact navigation. See the [current dashboard gallery](screenshots/current/README.md) for examples at three widths.

In Readings, label the selected measurement, units, sample dots and grid values. Draw lines only between consecutive intervals. Show the saved value and local timestamp on hover or tap. Provide one keyboard stop for the chart with arrow keys, Home, End and Escape. Keep the selected point visible and the tooltip within the plot.

## SMTP setup and sampled history

Put **Email alerts** above **Recent alerts**. One page-level **Refresh** updates both lists. Keep filters and failure messages separate. Show the saved host, encryption, sender and recipient in Alerts. Use the signed-in administrator session for changes. Ask only for SMTP credentials when relay sign-in is enabled. Keep event filters and cooldown under Email rules. Before disabling delivery, explain what will be removed and offer a separate confirmation button. Reopen credential fields empty. Distinguish a verified connection, a queued test and SMTP acceptance. Keep raw relay responses private.

Use the dashboard power mark alongside the PowerAcorn name in email. Label each message in words and reinforce the category with mint for tests and recovery, amber for warnings and coral for urgent alerts. Lead with the event and show charge and estimated runtime only when recorded. Separate outage lows from readings at recovery. Keep the message readable on a phone, in dark mode and with images disabled.

## Returning to UPS setup

After verified USB setup, link to **Shutdown → This server**. Keep **Turn on server protection** there for both new and existing installations. Keep it separate from **Start over**. Require explicit selection of the UPS actually powering the host, acknowledgement of single-supply wiring, and administrator confirmation. When the managed primary is active, show the supply, login evidence and Troubleshooting link. Preserve recovery and scan state independently.

Explain why USB changes are unavailable during automatic shutdown. Use **Scan for UPS** to open a dialog for additions and removals with persistent identifiers and a separate removal confirmation. In UPS devices, mark remote sources and show recognized local driver capabilities in a read-only dialog. List commands as text so inspection cannot be mistaken for execution.

## Critical states and recovery

Show overload, alarm, battery replacement and bypass ahead of a normal utility label. Keep a separate warning list with explicit text for simultaneous faults. During loss of all readings, show each last-known power state and timestamp, hide old measurements and keep native protection guidance available. Offer optional guest labels under Sharing and access and explain the exposure over HTTP.

Failed checks use an alert with a visible warning border. Show report filters before dependent reports. Use local dates for observations, UTC for CSV, and visible units in chart ranges and tooltips. Group event filters with Recent alerts and show delivery failures in the email history.

### Confirming protection and recovery

Use wrapping radio labels for the host supply so two identical USB devices can be distinguished on a phone. Show the identifier and available USB details before confirmation. Explain the effect on shared outlets, restart behavior and manual removal. A failed confirmation shows **Protection unconfirmed** with an alert and a Troubleshooting action. Success requires a confirmed response and uses a separate text heading. Preserve low battery alongside other alarms. Give remote devices a network and certificate check instead of local USB troubleshooting.

Use a full-width row with a rotating chevron, visible keyboard focus and the surrounding panel color for expandable settings. Separate adjacent rows with a single rule. Use the PowerAcorn accent for interaction states. Show the current selection outside the disclosure where needed. Keep ordinary fields mounted and reveal hidden invalid inputs. Mount separate credential editors only while open so closing clears their inputs.

## About

Keep the installed version, build number, source revision, platform and update actions visible. Group system details and per-UPS NUT driver reports separately from the searchable server and dashboard component tables. Keep the version and license beside each name on narrow screens. Release links refer to the installed version even after another update ships. The component list works offline.

## Protected devices

On the signed-in monitor, group enabled devices under their UPS. Pair the reachable count with each device’s name, status in words, threshold and last reply. Repeat status on Other devices. Between deferred port checks, show the age of a previous reply in amber after 45 seconds. Only Online and Back online count as reachable. Keep reachability separate from the command result and explain what a reply proves.

List SSH first and select it for new devices. Preserve the saved connection method on edits. Explain that a NUT client decides when to shut down on the device itself. Saving a device does not configure NUT sharing.

New SSH devices have five steps. Start with Device details and explain where to find the IP address. Put the selected device guide inside SSH connection. Expand it on first setup and collapse it when editing. Explain that commands vary by model and version. Verify SSH login checks the account automatically and shows the fingerprint. Keep Next disabled until the login succeeds. Offer Back and Try again on failure. Finish with command and timing, then review and save. Keep passwords out of the review. For edits, skip the login check when keeping saved credentials. Review checks the proposed command without running it. Show when permission remains uncertain. Keep Test connection for repeat checks and Test shutdown for an intentional power-off after saving. Warn that forcing Windows apps to close loses unsaved work. Show a timing warning when the selected threshold leaves little room before native server shutdown.
