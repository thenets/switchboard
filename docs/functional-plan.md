# Making the new UI real: plan

The new UI copied from the reference recording has screens and controls that
are only for show. This plan matches each one to a feature that is already
built or planned (TN-484 channels and tasks, voice, workers, renaming),
easiest first. It is a plan only; nothing here is built yet.

## 1. Wiring only: the server already has the route
| # | Control | Needs |
|---|---|---|
| 1 | Tasks tab always mixes in the recording's sample tasks | Show samples only with `SB_SAMPLE_TASKS=1`, as the other screens do. |
| 2 | Sidebar "+ New channel" (does nothing) | A small sheet (name, folder, agent) → `POST /channels`. |
| 3 | More sheet "Archive session" (does nothing) | Confirm → `DELETE /sessions/{id}`; close the page. |
| 4 | More sheet "Open in ‹agent›" | Open the existing live terminal page for the session. |
| 5 | Sessions sheet "+ New session" (an alert telling you to use the Mac) | An agent picker from `GET /agents` and a folder → `POST /sessions`. The Add to chat sheet's "New session" goes to the same picker. |
| 6 | Tasks "Scheduled" rows | A menu with Pause, Resume and Delete → the existing `/schedules/{id}` routes. |
| 7 | Search in Tasks, and "Newest/Oldest first" | Filter and sort on the phone. |

## 2. Small server additions
| # | Control | Needs |
|---|---|---|
| 8 | "Stopped 12 min ago" in the Sessions sheet | The server records each session's last activity time and sends it; the app shows it relative to now. |
| 9 | Task page "Mark resolved" (only closes the page) | A resolved flag on a task (`POST /tasks/{id}/resolve`), so it moves to Resolved. |
| 10 | Channel Instructions and Customize (saved only on the phone) | Store them on the channel on the server. The instructions are sent to the channel's worker with each task; the icon and colour show on every device. |
| 11 | Voice orb level (faked) | Drive it from the real microphone and playback levels. Phone only. |

## 3. Planned follow-ups (TN-484), medium
| # | Control | Needs |
|---|---|---|
| 12 | "Needs input" card text | Permission-card summaries: the agent's lines just above a prompt, up to 200 characters, on the card. |
| 13 | More sheet "Background tasks" | List and manage the session's channel schedules (built on #6). |
| 14 | Task page "What … is doing" checklist and "Decisions and updates" | Today they are built from start, end and the reply. Making them real needs the worker's progress (to-do list and decisions) read from its output, or reported by main. |

## 4. Harder, or not planned yet
| # | Control | Needs |
|---|---|---|
| 15 | Add to chat: Photos, Camera, Add files | An upload route, storage on the Mac, and handing the file to the worker or to main. |
| 16 | Tasks "Suggested" with Start, and "Important / Can wait" | Main proposes and ranks tasks: connector-triggered routing (a TN-484 follow-up), from mail, Linear and webhooks. |
| 17 | Access sheet: Files, Mail, Calendar, connectors; Add to chat: Plugins, Skills | Managing main's MCP connectors and skills from the phone. Not designed yet. |
| 18 | Make tab: files grid, Share, Rename, Delete | Nothing planned matches. It would be a list of files the agents produced. Needs its own design. |
