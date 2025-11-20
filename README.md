# Chromium Finder

A Go tool that correlates Chromium binaries from [Google's Chromium snapshot storage](https://commondatastorage.googleapis.com/chromium-browser-snapshots/index.html) with Chromium source commits from the [Chromium Git repository](https://chromium.googlesource.com/chromium/src/+refs).

## Features

- **Version number support** - Search by version (e.g., `v125`, `125.0.6422.0`)
- **List all platforms** - 33+ platforms including Linux, Mac, Windows, Android
- **Filter by position or hash** - Use commit position numbers or git hash prefixes
- **Actual binary URLs** - Get direct download links for:
  - Chrome browser packages (`chrome-linux.zip`, `chrome-win.zip`, etc.)
  - ChromeDriver (`chromedriver_linux64.zip`)
  - Content shell, DevTools, and more
- **Detailed metadata** - View:
  - Position number and git commit hash
  - Creation timestamps
  - File sizes
  - Version information (when available)

## Installation

```bash
go build -o chromium-finder
```

## Usage

### List all available platforms

```bash
./chromium-finder -list-platforms
```

This will display all 33+ available platforms including:
- `Linux_x64` - Linux 64-bit builds
- `Mac` - macOS builds
- `Mac_Arm` - macOS ARM (Apple Silicon) builds
- `Win_x64` - Windows 64-bit builds
- `Android` - Android builds
- And many more...

### Search for snapshots by platform

```bash
# Get the latest 10 snapshots for Linux x64
./chromium-finder -platform Linux_x64

# Get the latest 5 snapshots for Mac
./chromium-finder -platform Mac -limit 5
```

### Filter by version number

The tool now supports Chromium version numbers! It will automatically resolve version numbers to their corresponding commit positions.

```bash
# Find snapshots for Chromium version 125
./chromium-finder -platform Linux_x64 -version v125 -limit 3

# Find snapshots for version 126
./chromium-finder -platform Mac -version 126 -limit 3

# Use full version number
./chromium-finder -platform Win_x64 -version 125.0.6422.0 -limit 2
```

**How it works:**
1. Queries the Chromium git repository for the version tag (e.g., `125.0.6368.0`)
2. Extracts the commit hash and position number from the tag
3. Searches for snapshots near that position

### Filter by position number

```bash
# Find exact position number
./chromium-finder -platform Linux_x64 -version 1000000 -limit 1

# Find all positions starting with "1000"
./chromium-finder -platform Mac -version 1000 -limit 10

# Find by position hash prefix (for hash-based positions)
./chromium-finder -platform Linux_x64 -version 023ca1a -limit 5
```

**Note**: The position filter matches against the position identifier (directory name), which can be either:
- A numeric position (e.g., `1000000`, `100002`)
- A git hash used as position (e.g., `023ca1a208be4349534e73032671f4ee8004e553`)

## Command-line Flags

- `-platform` - Target platform (required unless using -list-platforms)
- `-version` - Version filter (e.g., v125, 125.0.6422.0, position number like 1000000, or git hash prefix)
- `-limit` - Maximum number of results to return (default: 10)
- `-list-platforms` - List all available platforms

## Examples

### Example 1: Find builds for Chromium version 125

```bash
./chromium-finder -platform Linux_x64 -version v125 -limit 3
```

Output:
```
Searching for Chromium binaries...
Platform: Linux_x64
Resolved tag 125.0.6368.0 to commit aeb7eb889ff9 at position 1275351
Version: v125 (resolved to position 1275351)
Limit: 1

Found 1 snapshot(s):

=== Snapshot 1 ===
Position:     1275306
Git Hash:     c7f4c58f896a651eba80ad805ebdb49d19ebdbd4
Platform:     Linux_x64
Created:      2024-03-20T00:18:00.107Z

Binaries:
  - chrome-linux.zip (173.9 MB)
    https://commondatastorage.googleapis.com/chromium-browser-snapshots/Linux_x64/1275306/chrome-linux.zip
  - chromedriver_linux64.zip (8.7 MB)
    https://commondatastorage.googleapis.com/chromium-browser-snapshots/Linux_x64/1275306/chromedriver_linux64.zip
  - content-shell.zip (104.4 MB)
    https://commondatastorage.googleapis.com/chromium-browser-snapshots/Linux_x64/1275306/content-shell.zip
  - devtools-frontend.zip (88.9 MB)
    https://commondatastorage.googleapis.com/chromium-browser-snapshots/Linux_x64/1275306/devtools-frontend.zip
  - headless-shell.zip (94.7 MB)
    https://commondatastorage.googleapis.com/chromium-browser-snapshots/Linux_x64/1275306/headless-shell.zip
  - mojojs.zip (232.4 KB)
    https://commondatastorage.googleapis.com/chromium-browser-snapshots/Linux_x64/1275306/mojojs.zip
  - updater.zip (16.3 MB)
    https://commondatastorage.googleapis.com/chromium-browser-snapshots/Linux_x64/1275306/updater.zip

Base URL:     https://commondatastorage.googleapis.com/chromium-browser-snapshots/Linux_x64/1275306/
API URL:      https://www.googleapis.com/storage/v1/b/chromium-browser-snapshots/o?prefix=Linux_x64/1275306/
```

### Example 2: Find specific version with full version number

```bash
./chromium-finder -platform Win_x64 -version 125.0.6422.0 -limit 2
```

### Example 3: Browse builds by position number

```bash
./chromium-finder -platform Mac -version 1000000 -limit 1
```

### Example 4: Find builds by git hash

```bash
./chromium-finder -platform Linux_x64 -version 023ca1a -limit 1
```

## How It Works

1. **Resolves version numbers** (if provided) to commit positions via Chromium git tags
2. **Fetches platform snapshots** from Google Cloud Storage API
3. **Retrieves REVISIONS file** for each snapshot containing git commit information
4. **Lists all binary files** in each snapshot with direct download URLs
5. **Displays results** with complete metadata and file sizes

## Data Sources

- **Chromium Binaries**: https://commondatastorage.googleapis.com/chromium-browser-snapshots/
- **Chromium Source**: https://chromium.googlesource.com/chromium/src/

## Snapshot Structure

Each Chromium snapshot typically contains:
- `chrome-*.zip` - Main Chromium browser
- `chromedriver_*.zip` - WebDriver for automation
- `content-shell.zip` - Chromium content shell
- `devtools-frontend.zip` - Developer tools
- `REVISIONS` - Version information file

## License

MIT
