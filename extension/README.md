# Jobscout Browser Companion v3.2.0

**Agentic Browser Automation MVP** — Detect jobs, autofill applications, and track your job search directly from your browser.

## Features

- **Job Detection** — Automatically detects job listings on LinkedIn, Indeed, Glassdoor, Greenhouse, Lever, Workday, Ashby, and SmartRecruiters
- **Autofill Engine** — Fills application forms with your Jobscout profile data (name, email, phone, LinkedIn, website, skills, cover letter)
- **Application Tracking** — Track applications directly from the job page with one click
- **Save Jobs** — Save jobs to your Jobscout dashboard from any job listing page
- **Resume Optimization** — Open Jobscout's resume optimizer pre-filled with job details
- **Cover Letter Generator** — Generate cover letters from the extension popup
- **Smart Badge** — Extension icon shows a blue dot when you're on a job page

## Installation

### Development (Local)

1. Open Chrome and navigate to `chrome://extensions/`
2. Enable **Developer mode** (toggle in top right)
3. Click **Load unpacked**
4. Select the `/extension` directory from this repo
5. The extension icon will appear in your toolbar

### Production (Chrome Web Store)

Coming in Week 4-5 of the roadmap.

## Setup

1. **Sign in to Jobscout** — Open the extension side panel and click "Sign in securely". New users should choose "Create an account"; signup happens in the Jobscout web app, never inside the extension.
2. **Complete your profile** — Fill in your profile at http://localhost:5173/profile so autofill has data to work with
3. **Enable autofill** — In the extension settings, ensure "Enable Autofill" is checked

## How to Use

### Detecting Jobs
When you visit a job listing page (LinkedIn, Indeed, etc.), the extension automatically:
- Detects the job title, company, location, and description
- Shows a floating Jobscout panel in the bottom-right corner
- Allows you to save the job, optimize your resume, or generate a cover letter

### Autofilling Applications
When you visit an application form page:
- The floating panel switches to "Application Mode"
- Click **Autofill Form** to automatically fill in your details
- The extension intelligently maps form fields to your profile data
- Click **Track Application** to record the application in your Jobscout dashboard

### Using the Popup
Click the extension icon in your toolbar to:
- See currently detected job details
- Save the job to Jobscout
- Optimize resume for this job
- Generate a cover letter
- View your job search stats (saved, applied, interviews)
- Access extension settings

### Context Menu (Right-Click)
Right-click anywhere on a job page and select **"Save Job to Jobscout"** to quickly save without opening the popup.

### Queue for Review

When you find a job you're interested in but want to review it later:
- Click **Queue for Review** in the floating panel or popup
- The job will be added to your Jobscout Review Queue
- Visit `/review-queue` in the Jobscout app to approve, reject, or modify before applying
- This is the "Human-in-the-Loop" safety mechanism for autopilot applications

## OmniSaveAI saved-library capture

OmniSaveAI can capture the user-authorized visible saved-content pages from **LinkedIn Saved Posts**, **Medium Lists/Reading List**, **Substack Saved/Home**, and **Instagram Saved Activity**. Full-history mode is opt-in, bounded by an item limit, resumable after service-worker or browser interruption, and protected by deduplication and platform-host validation. The companion never receives passwords, reads private messages or unrelated tabs, bypasses login walls, or submits/shares source content.

For private libraries, open the authenticated saved page in the same browser profile, connect the companion from the Jobscout OmniSaveAI page, enable Full-history capture, and choose **Sync open saved pages**. If the companion is not connected, OmniSaveAI intentionally reports `Paused` / `Not synced` instead of claiming that the library is empty. If supported saved tabs are open but no visible source links are found, the companion reports an explicit `no_visible_sources` diagnostic rather than returning a successful empty result. The service worker can recover a missing collector on already-open supported saved pages by dynamically injecting the collector only after strict HTTPS URL validation.

## Supported Platforms

| Platform | Job Detection | Autofill | Notes |
|----------|--------------|----------|-------|
| LinkedIn | ✅ | ✅ | Full support including Easy Apply detection |
| Indeed | ✅ | ✅ | Job view and search results |
| Glassdoor | ✅ | ✅ | Job listings and applications |
| Greenhouse | ✅ | ✅ | ATS application forms |
| Lever | ✅ | ✅ | ATS application forms |
| Workday | ✅ | ✅ | Workday-hosted application forms |
| Ashby | ✅ | ✅ | Ashby ATS forms |
| SmartRecruiters | ✅ | ✅ | SmartRecruiters application forms |
| Generic / Others | ✅ | ✅ | Fallback detection for any job page |

## Architecture

```
extension/
├── manifest.json       # Manifest V3 with permissions
├── background.js       # Service worker: auth, caching, API calls
├── content.js          # Content script: job detection, autofill, UI panel
├── content.css         # Styles for floating panel and animations
├── popup.html          # Extension popup UI
├── popup.js            # Popup controller
├── popup.css           # Popup styles
├── icons/              # Extension icons (16x16, 48x48, 128x128)
└── README.md           # This file
```

### How It Works

1. **Content Script Injection** — `content.js` is injected only on declared supported job-board patterns; `omnisave_capture.js` is injected only on declared saved-library patterns such as LinkedIn Saved Posts, Medium Lists, and Substack Saved, with a strict dynamic recovery path for already-open supported HTTPS tabs
2. **Platform Detection** — The script uses CSS selectors to identify which platform you're on and extract job data
3. **SPA Navigation** — A MutationObserver watches for URL changes and re-runs detection on SPA navigation (LinkedIn, etc.)
4. **Floating Panel** — A context-aware UI panel is injected into the page with relevant actions
5. **Autofill Engine** — Maps form fields to your profile data using name/label/id matching
6. **Background Service** — `background.js` handles API calls to the Jobscout backend, caches profile data, and manages authentication
7. **Secure Authentication** — The companion uses its own secure PKCE sign-in/session flow. The web app cannot push a JWT into the extension; external token-push requests are rejected by design.

## API Endpoints Used

The extension communicates with the configured Jobscout API base URL. Local development commonly uses `http://localhost:8085/api`; production deployments must use an HTTPS API URL configured through the extension options.

- `GET /api/v1/profile` — Fetch profile data for autofill
- `POST /api/v1/jobs/save` — Save a detected job
- `POST /api/v1/autopilot/applications` — Track an application
- `GET /api/v1/stats` — Get user's job search stats
- `POST /api/v1/resumes/{id}/optimize` — Optimize resume for a job
- `POST /api/v1/cover-letter/generate` — Generate cover letter

## Permissions

The extension requires these permissions. Host access is limited to supported job boards, saved-content pages, and Jobscout API surfaces; it does not request all-sites access.

- `activeTab` — Access current tab for job detection and autofill
- `storage` — Store configuration and profile cache locally
- `scripting` — Inject content scripts into job pages
- `tabs` — Detect page changes and update badge
- `clipboardWrite` — Copy generated cover letters to clipboard
- `notifications` — Show save/apply confirmations
- `contextMenus` — Right-click "Save Job to Jobscout" action

Host permissions for job sites and apply URLs are also declared in `manifest.json`.

## Development

### Reloading the Extension
After making changes to any extension file:
1. Go to `chrome://extensions/`
2. Find Jobscout Job Companion
3. Click the refresh icon (↻) or press `Ctrl+R` (Cmd+R on Mac)

### Debugging

**Content Script:**
- Open Chrome DevTools on a job page (F12)
- Go to Sources → Content scripts → Jobscout Job Companion
- Set breakpoints in `content.js`

**Background Script:**
- Go to `chrome://extensions/`
- Find Jobscout Job Companion
- Click "Service worker" link
- This opens a dedicated DevTools for the background script

**Popup:**
- Right-click the extension icon → Inspect popup
- Or: click the extension icon, then right-click inside popup → Inspect

### Testing Autofill

1. Go to a job application form (e.g., Greenhouse, Lever)
2. Open the extension popup
3. Click **Autofill Form**
4. Check the console for detailed field mapping logs

### Testing Job Detection

1. Go to LinkedIn Jobs or Indeed
2. Click on a job listing
3. The floating panel should appear within 2-3 seconds
4. If not, check console for detection errors

## Troubleshooting

| Issue | Solution |
|-------|----------|
| "Not authenticated" error | Complete the companion’s secure sign-in flow, then refresh the OmniSaveAI page |
| "No visible saved links" diagnostic | Keep the authenticated Medium, LinkedIn, or Substack saved page open, wait for its saved cards to render, and retry; the companion does not treat an empty collector result as a successful import |
| "Supported saved pages were open, but their collectors were unavailable" | Reload the extension, keep the source tab on its supported saved-library URL, and retry; dynamic recovery is restricted to supported HTTPS pages |
| Job not detected | Try refreshing the page. SPA navigation may need a moment to detect |
| Autofill not working | Ensure your profile is complete at http://localhost:5173/profile |
| Fields not filled correctly | Some custom forms may need manual entry. The extension shows which fields were filled |
| Extension not appearing | Check that the extension is enabled in `chrome://extensions/` |
| Token expired | Sign out and back in to Jobscout web app |

## Roadmap

- **v2.1.0** — Cover letter generation directly in the popup
- **v2.2.0** — Smart apply suggestions (detect if you're qualified)
- **v2.3.0** — Application tracking with status updates from email
- **v2.4.0** — Chrome Web Store release
- **v3.0.0** — Cloud agent integration (Browser-Use / Skyvern) for automated applications

## Changelog

### v3.2.0 (Current)
- Strict Manifest V3 extension-page CSP and restricted web-accessible resources
- OmniSaveAI full-history capture for LinkedIn, Medium, Substack, and Instagram saved libraries
- Durable checkpoint/resume behavior, bounded retry/backoff, and companion diagnostics
- Explicit autofill approval in both the side panel and floating in-page panel
- Native bridge method, payload, timeout, and lifecycle bounds
- Safe HTTPS-only evidence and source-link rendering

### v2.0.0
- Complete rewrite with comprehensive job detection across 8 platforms
- Autofill engine for application forms
- Application tracking from any job page
- Context menu right-click save
- Smart badge indicator on job pages
- Profile caching for faster autofill
- SPA navigation support (LinkedIn, etc.)

### v1.0.0 (Previous)
- Basic job detection for LinkedIn and Indeed
- Save jobs to Jobscout
- Simple popup UI

## License

MIT — See LICENSE in repository root.

## Side panel and agentic workflow

Jobscout 3.0 uses Chrome's side panel as the persistent browser workspace. Click the Jobscout toolbar icon to open it beside the current page. The panel reads the current supported job page, keeps the same signed-in session as the Jobscout web app, and exposes reviewable actions for saving a role, running fit analysis, opening the workspace, and queueing an application for human review.

Autofill is approval-gated in both the side panel and floating in-page panel. Each surface shows an explicit approval checkbox before it can fill fields, and the content script rejects autofill messages that do not carry the approval flag. Jobscout never clicks a final Submit button automatically; the user remains responsible for reviewing answers and completing submission.

To load the unpacked extension during development, open `chrome://extensions`, enable Developer mode, choose **Load unpacked**, and select this `extension/` directory. The release workflow also packages `Job-Tayari-Chrome-Extension.zip` alongside desktop installers.

## Page-aware agent workspace

Version 3.2 adds a review-first agent workspace to the side panel. Users can ask about the active page, use selected text, research across up to eight approved open tabs, or create a draft-only task. Every durable task is created in `awaiting_plan_approval`, and the side panel renders the proposed steps before the user can approve, reject, take over, or stop the task.

The Evidence shelf stores bounded, locally redacted notes with source URLs and capture timestamps. Email addresses, phone-like values, credential-like strings, and long numeric values are redacted before local persistence. Users can clear the shelf at any time. Page text is treated as untrusted content and cannot expand the task scope or authorize a browser action.

A context-menu command, “Ask Jobscout about this selection,” opens the side panel and inserts selected text into the prompt. Existing job detection, fit analysis, queueing, and approval-gated autofill remain available. Final application submission is not exposed by the extension.

The workspace intentionally does not provide arbitrary shell execution, password or MFA entry, CAPTCHA bypass, unrestricted cookie manipulation, silent message sending, or automatic final submission. Native messaging remains limited to the typed methods documented in `native-host/policy.go`.

Approved plans can now run the bounded read-only page-answer path through the authenticated gateway. The answer is rendered with its source list in the side panel. The “Open control room” action hands the durable task to `/desktop/tasks/:taskId`; the desktop protocol accepts only UUID task links and forwards them through the isolated preload bridge.
