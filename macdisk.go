package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"howett.net/plist"
)

// slice is one partition of the disk macOS lives on.
type slice struct {
	Dev   string `json:"dev"`
	Kind  string `json:"kind"` // mac, linux, windows, winsys, efi, stub, system, other
	Name  string `json:"name"`
	UUID  string `json:"uuid"`
	Size  int64  `json:"size"`
	Type  string `json:"type"`
	Mount string `json:"-"`
	off   int64
}

// layout is the partition map of the disk that the running macOS is on.
type layout struct {
	Disk  string  `json:"disk"`
	Size  int64   `json:"size"`
	Free  int64   `json:"free"` // inside the macOS partition
	Group string  `json:"-"`    // the volume group macOS started from
	Parts []slice `json:"parts"`
	mac   int     // index of the macOS partition
	sure  bool    // the position of every partition is known
}

// What diskutil calls the partition types that only Linux uses. Types without
// a name of their own are shown as their GUID.
var linuxTypes = []string{
	"0FC63DAF-8483-4772-8E79-3D69D8477DE4", // file system
	"0657FD6D-A4AB-43C4-84E5-0933C84B4F4F", // swap
	"E6D6D379-F507-44C2-A23C-238F2A3DF928", // LVM
	"A19D880F-05FC-4D3B-A006-743F0F84911E", // RAID
	"933AC7E1-2EB4-4F13-B844-0E14E2AEF915", // /home
	"4F68BCE3-E8CD-4DB1-96E7-FBCAF984B709", // root, x86-64
	"B921B045-1DF0-41C3-AF44-4C6F280D3FAE", // root, ARM 64
	"BC13C2FF-59E6-4262-A352-B275FD6F7172", // /boot
	"CA7D7CCB-63ED-4C53-861C-1742536059CC", // LUKS
}

func linuxType(s string) bool {
	return slices.Contains([]string{"Linux Filesystem", "Linux Swap", "Linux LVM", "Linux RAID"}, s) || slices.Contains(linuxTypes, strings.ToUpper(s))
}

var sliceRe = regexp.MustCompile(`^(disk\d+)s\d+$`)

var errLayout = tErr{"معرفتش أقرا تقسيم الهارد، فمش هلمس حاجة", "The partitions of the disk could not be read, so nothing will be touched"}

// readLayout lists the partitions around the running macOS. arm tells whether
// this is Apple silicon, where Linux brings a small APFS partition along.
func readLayout(r Runner, arm bool) (*layout, error) {
	info := func(what string) (d struct {
		APFSContainerReference, APFSVolumeGroupID, DiskUUID, DeviceIdentifier, Content string
		APFSContainerFree, PartitionMapPartitionOffset, Size                           int64
		Internal                                                                       bool
	}) {
		plist.Unmarshal([]byte(r.Out("diskutil-info-"+strings.ReplaceAll(what, "/", "root"), "diskutil", "info", "-plist", what)), &d)
		return
	}
	root := info("/")
	var all struct {
		AllDisksAndPartitions []struct {
			DeviceIdentifier   string
			Size               int64
			APFSPhysicalStores []struct{ DeviceIdentifier string }
			Partitions         []struct {
				Content, DeviceIdentifier, DiskUUID, VolumeName, MountPoint string
				Size                                                        int64
			}
		}
	}
	plist.Unmarshal([]byte(r.Out("diskutil-list", "diskutil", "list", "-plist")), &all)
	store := ""
	for _, d := range all.AllDisksAndPartitions {
		// Two stores are a Fusion Drive, which is not for us to take apart.
		if d.DeviceIdentifier == root.APFSContainerReference && len(d.APFSPhysicalStores) == 1 {
			store = d.APFSPhysicalStores[0].DeviceIdentifier
		}
	}
	m := sliceRe.FindStringSubmatch(store)
	if m == nil {
		return nil, errLayout
	}
	l := &layout{Disk: m[1], Free: root.APFSContainerFree, Group: root.APFSVolumeGroupID, mac: -1, sure: true}
	for _, d := range all.AllDisksAndPartitions {
		if d.DeviceIdentifier != l.Disk {
			continue
		}
		l.Size = d.Size
		for _, p := range d.Partitions {
			if !sliceRe.MatchString(p.DeviceIdentifier) {
				return nil, errLayout
			}
			x := info(p.DeviceIdentifier)
			if x.DeviceIdentifier != p.DeviceIdentifier || !strings.EqualFold(x.DiskUUID, p.DiskUUID) || p.DiskUUID == "" || x.PartitionMapPartitionOffset <= 0 {
				l.sure = false
			}
			l.Parts = append(l.Parts, slice{Dev: p.DeviceIdentifier, Name: p.VolumeName, UUID: strings.ToUpper(p.DiskUUID), Size: p.Size, Type: p.Content, Mount: p.MountPoint, off: x.PartitionMapPartitionOffset})
		}
	}
	if l.sure {
		slices.SortStableFunc(l.Parts, func(a, b slice) int { return cmp.Compare(a.off, b.off) })
	}
	for i := range l.Parts {
		p := &l.Parts[i]
		switch {
		case p.Dev == store:
			p.Kind, l.mac = "mac", i
		case linuxType(p.Type):
			p.Kind = "linux"
		case p.Type == "EFI":
			p.Kind = "efi"
		case p.Type == "Microsoft Basic Data" && (strings.EqualFold(p.Name, "BOOTCAMP") || p.Mount != "" && r.Exists(p.Mount+"/Windows/System32")):
			p.Kind = "windows"
		case p.Type == "Microsoft Reserved" || p.Type == "Windows Recovery":
			p.Kind = "winsys"
		case p.Type == "Apple_APFS_ISC" || p.Type == "Apple_APFS_Recovery" || p.Type == "Apple_Boot":
			p.Kind = "system"
		default:
			p.Kind = "other"
		}
	}
	if l.mac < 0 {
		return nil, errLayout
	}
	if arm { // the 2.5 GB container that starts Linux, always right before its EFI partition
		for i := range l.Parts[:len(l.Parts)-1] {
			if p := &l.Parts[i]; p.Kind == "other" && p.Type == "Apple_APFS" && p.Size > 2e9 && p.Size < 3.5e9 && l.Parts[i+1].Kind == "efi" {
				p.Kind = "stub"
			}
		}
	}
	return l, nil
}

func (l *layout) has(kind string) bool {
	return slices.ContainsFunc(l.Parts, func(p slice) bool { return p.Kind == kind })
}

// gap is the unused space right after the macOS partition: what macOS can
// grow into without moving anything.
func (l *layout) gap() int64 {
	if !l.sure {
		return 0
	}
	m, end := l.Parts[l.mac], l.Size
	if l.mac+1 < len(l.Parts) {
		end = l.Parts[l.mac+1].off
	}
	if g := end - m.off - m.Size; g > 1e9 {
		return g
	}
	return 0
}

// wipe is what removing Linux comes down to.
type wipe struct {
	Delete []slice `json:"delete"` // in this order
	Frees  int64   `json:"frees"`
	Apart  bool    `json:"apart"` // the space will not touch the macOS partition
	Shared *slice  `json:"shared,omitempty"`
}

// linux works out which partitions go when Linux is removed. Only types that
// Linux alone uses count, and what Linux brings along for starting up.
func (l *layout) linux(arm bool) (*wipe, error) {
	w := &wipe{}
	add := func(kind string) {
		for _, p := range l.Parts {
			if p.Kind == kind {
				w.Delete = append(w.Delete, p)
				w.Frees += p.Size
			}
		}
	}
	add("linux")
	add("stub") // it is known by the EFI partition behind it, so it goes before that
	other := l.has("other")
	switch {
	case len(w.Delete) > 0 && (l.has("linux") || !other):
	case arm && l.has("efi") && !other: // left over from an earlier removal; Apple silicon has none of its own
	default:
		return nil, tErr{"مفيش لينكس على هارد الماك", "There is no Linux on the disk of this Mac"}
	}
	if !l.sure {
		return nil, errLayout
	}
	for i, p := range l.Parts {
		switch {
		case p.Kind != "efi":
		case arm && (i > 0 && l.Parts[i-1].Kind == "stub" || !other && !l.has("stub")), !arm && i > 0:
			w.Delete = append(w.Delete, p)
			w.Frees += p.Size
		case !arm:
			w.Shared = &l.Parts[i]
		}
	}
	// What stays between macOS and the freed space keeps the two apart.
	gone := func(p slice) bool {
		return slices.ContainsFunc(w.Delete, func(d slice) bool { return d.UUID == p.UUID })
	}
	i := l.mac + 1
	for i < len(l.Parts) && gone(l.Parts[i]) {
		i++
	}
	w.Apart = slices.ContainsFunc(l.Parts[i:], gone) || slices.ContainsFunc(l.Parts[:l.mac], gone)
	return w, nil
}

func (w *wipe) ids() (out []string) {
	for _, p := range w.Delete {
		out = append(out, p.UUID)
	}
	slices.Sort(out)
	return
}

// erase carries the plan out as root. It reads the disk again first and after
// every step, and stops at the first thing that is not as planned.
func (t *rootTask) erase(r Runner, say func(T, int64, int64)) (any, error) {
	ctx := context.Background()
	l, err := readLayout(r, t.Arm)
	if err != nil {
		return nil, err
	}
	before := l.Parts[l.mac]
	notes := []T{}
	if len(t.IDs) > 0 {
		w, err := l.linux(t.Arm)
		if err != nil {
			return nil, err
		}
		if !slices.Equal(w.ids(), t.IDs) || before.UUID != t.Mac {
			return nil, tErr{"تقسيم الهارد اتغير من ساعة ما فحصته. افحص تاني.", "The partitions changed since they were checked. Scan again."}
		}
		if !t.Arm { // otherwise the Mac could look for the Linux that is gone
			if err := r.Do(ctx, nil, "/usr/sbin/bless", "--mount", "/", "--setBoot"); err != nil {
				notes = append(notes, T{"معرفتش أخلي الماك هو النظام الأساسي. لو الجهاز ماقامش على الماك لوحده، دوس على Option وانت بتفتحه واختار Macintosh HD، وبعدها اختاره من System Settings › General › Startup Disk.",
					"macOS could not be made the startup system. If the Mac does not start it by itself, hold Option while starting, choose Macintosh HD, then select it under System Settings > General > Startup Disk."})
			}
			if w.Shared != nil {
				if err := withEFI(r, w.Shared.Dev, false, func(dir string) error { return cleanESP(dir, t.Keep) }); err != nil {
					notes = append(notes, T{"ملفات إقلاع لينكس الصغيرة فضلت على قسم الـ EFI. مش بتأثر على حاجة، بس ممكن تشوف «EFI Boot» في قايمة Option.",
						"The small Linux boot files stay on the EFI partition. They do no harm, but EFI Boot may still show in the Option menu."})
				}
			}
		}
		for i, p := range w.Delete {
			say(T{"مسح " + p.title().Ar, "Removing " + p.title().En}, int64(i), int64(len(w.Delete)+1))
			at := slices.IndexFunc(l.Parts, func(q slice) bool { return q.UUID == p.UUID })
			if at < 0 || l.Parts[at].Kind != p.Kind || l.Parts[at].Size != p.Size || at == l.mac {
				return nil, errStopped(p.Dev)
			}
			dev := l.Parts[at].Dev // numbers can change while partitions go
			if p.Kind == "efi" && !t.Arm {
				mine := false
				if err := withEFI(r, dev, true, func(dir string) error { mine = linuxESP(dir); return nil }); err != nil || !mine {
					notes = append(notes, T{"سبت القسم " + dev + " عشان مش متأكد إنه بتاع لينكس لوحده.", "Partition " + dev + " stays, because it may not belong to Linux alone."})
					continue
				}
			}
			if p.Kind == "stub" {
				err = r.Do(ctx, nil, "/usr/sbin/diskutil", "apfs", "deleteContainer", dev)
			} else {
				err = r.Do(ctx, nil, "/usr/sbin/diskutil", "eraseVolume", "free", "free", dev)
			}
			if err != nil {
				return nil, err
			}
			if l, err = readLayout(r, t.Arm); err != nil {
				return nil, err
			}
			if p.Kind == "stub" { // some versions of macOS leave an empty partition behind
				at := slices.IndexFunc(l.Parts, func(q slice) bool { return q.off == p.off && q.Size == p.Size && q.Type != "Apple_APFS" })
				if at >= 0 && at != l.mac {
					if err := r.Do(ctx, nil, "/usr/sbin/diskutil", "eraseVolume", "free", "free", l.Parts[at].Dev); err != nil {
						return nil, err
					}
					if l, err = readLayout(r, t.Arm); err != nil {
						return nil, err
					}
				}
			}
			if l.Parts[l.mac].UUID != before.UUID || slices.ContainsFunc(l.Parts, func(q slice) bool { return q.UUID == p.UUID }) {
				return nil, errStopped(p.Dev)
			}
		}
	}
	res := map[string]any{"notes": notes, "grew": int64(0), "joined": len(t.IDs) == 0}
	if l.gap() > 0 {
		say(T{"ضم المساحة للماك. ممكن الجهاز يقف شوية، سيبه.", "Giving the space to macOS. The Mac may freeze for a while; leave it."}, 0, 0)
		if err := r.Do(ctx, nil, "/usr/sbin/diskutil", "apfs", "resizeContainer", l.Parts[l.mac].Dev, "0"); err != nil {
			res["notes"] = append(notes, T{"المساحة فضيت بس ماك ماعرفش ياخدها. اعمل إعادة تشغيل وافتح HackFix ودوس «ضم المساحة». لو اتكررت: افتح Recovery › Disk Utility ودوس First Aid على هارد الماك، وجرّب تاني. (" + err.Error() + ")",
				"The space is free, but macOS could not take it. Restart, open HackFix and press Give it to macOS. If it happens again, run First Aid on the Mac disk from Recovery > Disk Utility and try once more. (" + err.Error() + ")"})
			return res, nil
		}
		if l, err = readLayout(r, t.Arm); err != nil {
			return nil, err
		}
		res["grew"] = l.Parts[l.mac].Size - before.Size
	}
	return res, nil
}

func errStopped(dev string) error {
	return tErr{"وقفت عند " + dev + " عشان الهارد مش زي ما كان متوقع. الماك نفسه مالمستوش. افحص تاني.", "Stopped at " + dev + " because the disk is not as expected. macOS itself was not touched. Scan again."}
}

func (p slice) title() T {
	n := map[string]T{"linux": {"لينكس", "Linux"}, "efi": {"ملفات إقلاع لينكس", "the Linux boot files"}, "stub": {"مُقلع لينكس", "the Linux starter"}}[p.Kind]
	size := fmt.Sprintf(" (%.0f GB)", float64(p.Size)/1e9)
	if p.Size < 1e9 {
		size = fmt.Sprintf(" (%.0f MB)", float64(p.Size)/1e6)
	}
	return T{n.Ar + size, n.En + size}
}

// usbDisk is a drive that may be erased to make an installer.
type usbDisk struct {
	Dev   string   `json:"dev"`
	Name  string   `json:"name"`
	Size  int64    `json:"size"`
	Holds []string `json:"holds"` // names of the volumes on it
}

// maxUSB keeps external hard disks, which hold somebody's files, off the list.
const maxUSB = 300e9

func macUSB(r Runner) []usbDisk {
	var all struct {
		AllDisksAndPartitions []struct {
			DeviceIdentifier, VolumeName string
			Partitions                   []struct{ VolumeName string }
			APFSPhysicalStores           []struct{ DeviceIdentifier string }
			APFSVolumes                  []struct{ VolumeName string }
		}
	}
	plist.Unmarshal([]byte(r.Out("diskutil-list-external", "diskutil", "list", "-plist", "external")), &all)
	out := []usbDisk{}
	for _, d := range all.AllDisksAndPartitions {
		var x struct {
			DeviceIdentifier, MediaName, BusProtocol, VirtualOrPhysical string
			Internal, WholeDisk, SystemImage, WritableMedia             bool
			Size                                                        int64
		}
		plist.Unmarshal([]byte(r.Out("diskutil-info-"+d.DeviceIdentifier, "diskutil", "info", "-plist", d.DeviceIdentifier)), &x)
		if x.DeviceIdentifier != d.DeviceIdentifier || x.Internal || !x.WholeDisk || x.SystemImage || !x.WritableMedia || x.VirtualOrPhysical != "Physical" ||
			x.BusProtocol != "USB" || x.Size > maxUSB || x.Size <= 0 {
			continue
		}
		u := usbDisk{Dev: x.DeviceIdentifier, Name: strings.TrimSpace(x.MediaName), Size: x.Size, Holds: []string{}}
		add := func(n string) {
			if n != "" && n != "EFI" {
				u.Holds = append(u.Holds, n)
			}
		}
		add(d.VolumeName)
		for _, p := range d.Partitions {
			add(p.VolumeName)
		}
		for _, c := range all.AllDisksAndPartitions { // APFS volumes on this drive
			for _, s := range c.APFSPhysicalStores {
				if strings.HasPrefix(s.DeviceIdentifier, d.DeviceIdentifier+"s") {
					for _, v := range c.APFSVolumes {
						add(v.VolumeName)
					}
				}
			}
		}
		out = append(out, u)
	}
	return out
}

// sameUSB finds the chosen drive again and refuses when another one took its
// place.
func sameUSB(r Runner, want usbDisk) error {
	for _, u := range macUSB(r) {
		if u.Dev == want.Dev && u.Name == want.Name && u.Size == want.Size {
			return nil
		}
	}
	return tErr{"الفلاشة اتشالت أو اتغيرت. وصّلها تاني واختارها من الأول.", "The drive was unplugged or changed. Plug it in again and choose it once more."}
}

var errNoUSB = errors.New("unknown drive")
