# HackFix 5.1

**[Download the latest version](../../releases/latest)** · [Website](https://ahmed-gg-gg.github.io/HackFix/) · [العربية](README.ar.md) · [Terms of use](TERMS.md) · [Privacy policy](PRIVACY.md)

HackFix helps you install macOS on an ordinary PC (a Hackintosh) and solves the problems that come after. It finds out by itself which parts are in the computer and picks the driver for each, so you do not need to know anything about kexts. There are two editions:

| Edition | When | What it does |
|---|---|---|
| **HackFix-Windows** | before the installation | checks the computer, says what suits it, builds the EFI and prepares the USB drive |
| **HackFix-Mac** | after the installation | moves the boot files to the disk, repairs problems and tries one solution after another |

If the computer was made by Apple, both editions have a page for installing **Windows and Linux** on it, removing them again and returning to macOS.

![HackFix on Windows](docs/img/en.webp)

The Mac edition is copied to the USB drive by itself, so there is no need to download it.

**19 languages:** English, Arabic, Chinese (Simplified and Traditional), Spanish, Hindi, Portuguese, French, Russian, German, Indonesian, Japanese, Turkish, Korean, Vietnamese, Italian, Bengali, Urdu and Persian. HackFix starts in the language of your browser. The translations were written with AI and have not been reviewed by native speakers; please report mistakes under [Issues](../../issues).

When it opens for the first time it shows its [terms of use](TERMS.md) and [privacy policy](PRIVACY.md). Nothing runs before you accept them. In short: HackFix has no account, no tracking and no server, and collects nothing.

> HackFix does not belong to Apple. Apple's licence allows macOS on Apple computers only; the decision is yours.

## Windows edition
Needs Windows 10 or 11 (64-bit), an internet connection and a USB drive of 4 GB or more.

1. Download `HackFix-Windows.zip` from the [download page](../../releases/latest), unpack it and open `HackFix.exe`. The page opens in your browser, but everything runs on your computer.
2. The program is not signed, so Windows may stop it the first time: press **More info**, then **Run anyway**.
3. Plug in the USB drive, press **Prepare everything for me** and follow the steps.

- **Check:** it says right at the start whether the computer can run macOS, which version suits it and what will not work.
- **One button:** it builds the boot files (EFI) for your computer from the official OpenCore, downloads macOS from Apple, checks Apple's signature, copies everything to the drive and verifies it.
- **It stopped?** Click what you see on the screen (black screen, stuck at the logo, prohibited sign…). HackFix changes one thing on the drive, you try again and tell it whether that helped. If not, it takes the change back and tries the next one.
- **Windows pushed macOS away?** After an update Windows often puts itself first. A button puts OpenCore back on top of the boot list.
- **macOS next to Windows:** steps made for the size of your disk. HackFix does not touch its partitions.

## Mac edition
Needs macOS 11 or later. Repairs to the boot files need OpenCore.

1. Download `HackFix-Mac.zip` from the [download page](../../releases/latest), unpack it, move `HackFix.app` to Applications and open it.
2. If macOS stops it: **System Settings > Privacy & Security > Open Anyway**.

- **Move it to the disk:** when macOS was started from the USB drive, HackFix notices and offers to move the boot files, so that the computer starts without it. Files of Windows stay as they are.
- **Fix everything:** one button for all problems with a known solution.
- **What does not work?** No sound, brightness, touchpad, sleep, Wi-Fi… it tries the solutions for your computer one after another, and puts everything back if none of them helps.
- **The sound worked, then stopped:** it brings the output back to the speakers, lets the audio chip start afresh with a short sleep, and on HP laptops with the ALC285 chip switches the speaker amplifier on at every start and wake (experimental).
- **An external monitor stays black:** it goes through the connectors of Intel graphics one by one.
- It works with any EFI that holds OpenCore, even if HackFix did not make it.

## About 70 problems, in both editions
Both editions hold the same list, with a search box. For most of them HackFix tries the solutions by itself; for the rest it gives the steps. Where no driver exists for a part, it says so and names what works instead, such as a USB adapter or a free app. What needs a running macOS is done by the Mac edition; everything in the EFI can also be repaired from Windows, on the boot drive.

## Real Apple computers

| | Intel | Apple silicon |
|---|---|---|
| **Windows** | Windows 10 next to macOS, with Apple's Boot Camp Assistant | inside macOS only (VMware Fusion) |
| **Linux** | Ubuntu next to macOS. HackFix downloads the right image (the ordinary one or the one for T2) and writes the USB drive | M1, M2 and M3 with the official [Asahi Linux](https://asahilinux.org/) installer; not yet on M4 and later |
| **Remove Windows** | Apple's program, which HackFix opens for you | delete the virtual machine |
| **Remove Linux** | a button in HackFix | a button in HackFix |
| **Back to macOS** | finds the newest version for the model, downloads it from Apple and makes a USB drive | the same |

Removing Linux is the only thing that changes the partitions of a disk:
- It deletes only partitions of a type that Linux alone uses, and the boot files of Linux. It never touches the macOS partition, Windows or Apple's own partitions.
- It shows the names and sizes first, and starts only after you agree and the charger is connected.
- It reads the disk again before and after every step and stops if anything is not as expected.
- **So far this has been tried with Apple's own tools on virtual disks, not on the disk of a real Mac.** Try it on a computer without important files first, and always have a backup.

## New graphics cards
Apple never made drivers for these. Open projects do, all of them **experimental**, and HackFix says so before you start:

| Graphics | Project | What HackFix does |
|---|---|---|
| Intel Xe, 11th to 14th generation, N100 and relatives | [WhateverXe](https://github.com/b00t0x/WhateverXe) | everything; the last part is a button inside macOS |
| Radeon 680M / 660M | [Radeonized](https://github.com/FranciumOS-org/Radeonized) | prepares the computer; you install the driver from the project's page |
| Radeon 780M / 760M (macOS 26 only) | [nullarc](https://github.com/luuumi-dev/nullarc) | the same |
| Built-in Radeon Vega | [NootedRed](https://github.com/ChefKissInc/NootedRed) | the same |
| GTX 16 and RTX 20 to 50 | [NullMoth](https://github.com/nullmoth/nvidia-macos-driver) | the same |

## What does not work
- macOS 27 on Intel and AMD, and computers with an ARM processor (Snapdragon).
- Computers whose only graphics are Core Ultra, Radeon 740M, the built-in Radeon of the Ryzen 7020 and 7045 series, or old Celeron and Atom graphics.
- Intel Smart Sound microphones, and Wi-Fi from MediaTek and Qualcomm.
- With experimental graphics, sleep and Netflix may not work.

HackFix goes by the numbers of the parts, not by a list of models, so it can check any computer, even one nobody has tried. A part without a driver stays off, and HackFix names it and a way around it.

## Safety and privacy
- The Windows edition writes only to the USB drive you choose. An older EFI folder on it is renamed to `EFI-old`.
- An existing EFI is never changed without a preview and a backup. New files are compared before they replace the old ones, and the old ones come back if something fails.
- Every download is checked against its SHA-256 checksum, and macOS against Apple's signature.
- There is no account and no tracking, and the results of the checks are not sent to anyone.
- HackFix does not make up serial numbers. Backups hold the serial number of your computer, so do not share them.

## For developers
- `./build.sh` builds both editions into `dist/`. On Linux it needs [rcodesign](https://github.com/indygreg/apple-platform-rs/releases) for the signature.
- `go test .` runs the tests. `ONLINE=1` adds real downloads. `HF_REAL=1`, as root on a Mac nobody works on, runs Apple's own disk tools on disks that are only files.
- GitHub Actions runs all of it on Windows and macOS, and then starts the finished programs there: `check.yml` on every change, `apple-silicon.yml` once a week and by hand.
- **New version:** change `appVersion` in `build.go` and `winres/winres.json` (rebuild the `.syso` as `build.sh` says) and push a tag with the same number, such as `v5.1`. GitHub builds and publishes it. Then raise `app` in `data/know.json`, so that people with an older version hear about it.
- **New solutions:** `data/know.json` holds the list of drivers and settings. Published programs look at the copy in this repository every six hours at most, so a new solution reaches everyone without a new version. Raise `date` and run `go test .` before pushing. Whoever can change that file can put boot files on other people's computers, so protect the account.
- **Translations:** `lang/en.txt` holds all texts, and each language is a file next to it with the same numbers. `go test -run LangSource -update .` brings the English one and `TERMS.md` up to date after a text has changed.

## Licence
HackFix is free: use it, and pass it on unchanged. The source is here for everyone to read and check, but it does not have an open-source licence yet. The parts made by others keep their own licences, listed in [THIRD-PARTY.txt](THIRD-PARTY.txt).
