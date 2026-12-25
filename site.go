package main

// What the project's web page says beyond the texts the app already has.
// The pages in docs/ are written by  go test -run Site -update .
var site = struct{ title, lead, win, winT, mac, macT, ask, new, tell, source T }{
	T{"سطّب ماك على جهازك، وصلّح اللي مش شغال", "Install macOS on your PC, and fix what does not work"},
	T{"مجاني، من غير حساب، وبـ 19 لغة.", "Free, without an account, in 19 languages."},
	T{"نزّل للويندوز", "Download for Windows"},
	T{"بيفحص جهازك، ويبني ملفات الإقلاع، ويجهّز الفلاشة.", "Checks your computer, builds the boot files and prepares the USB drive."},
	T{"نزّل للماك", "Download for Mac"},
	T{"بيصلّح ماك بعد التسطيب. وعلى أجهزة Apple بينزّل ويندوز ولينكس ويشيلهم.", "Repairs macOS after the installation. On Apple computers it installs Windows and Linux and removes them."},
	T{"التطبيق مش موقّع، فالنظام بيسأل أول مرة. على الويندوز دوس More info وبعدين Run anyway. على الماك افتح System Settings › Privacy & Security ودوس Open Anyway.",
		"The program is not signed, so the system asks the first time. On Windows press More info, then Run anyway. On a Mac open System Settings > Privacy & Security and press Open Anyway."},
	T{"لسه جديد", "Still new"},
	T{"HackFix متجرب لحد دلوقتي على أجهزة وهمية بس. خد نسخة من ملفاتك الأول، وقولنا حصل إيه معاك.", "So far HackFix has only been tested on simulated computers. Back up your files first, and tell us how it went."},
	T{"الكود على GitHub", "Source code on GitHub"},
}
