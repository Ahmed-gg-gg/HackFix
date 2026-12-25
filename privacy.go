package main

// The privacy policy is shown next to the terms, in the app and as PRIVACY.md.
// It must say what the code does: whoever adds a download, a file or something
// that is read from the computer changes it here as well.
var privacy = []Term{
	{T{"باختصار", "In short"},
		T{"HackFix مش بيجمع أي حاجة عنك. مفيش حساب، ولا إعلانات، ولا تتبّع، ولا سيرفر خاص بيه. اللي بيعرفه عن جهازك بيفضل على جهازك، ومفيش حاجة بتتباع أو بتتبعت لحد.",
			"HackFix collects nothing about you. It has no account, no advertising, no tracking and no server of its own. What it learns about your computer stays on your computer, and nothing is sold or passed on."}},
	{T{"بيقرا إيه من جهازك", "What it reads on your computer"},
		T{"عشان يعرف الإعدادات المناسبة بيقرا: القطع اللي في الجهاز، وجداول الـ BIOS، والهاردات وأقسامها، والتعريفات الشغالة، وشوية إعدادات للنظام، وعلى الماك كمان تقارير انهيار النظام وأسامي الأجهزة الوهمية. مش بيفتح مستنداتك ولا صورك ولا رسايلك ولا باسورداتك ولا المتصفح.",
			"To find the right settings it reads the list of parts, the firmware tables, the disks and their partitions, the drivers in use and some system settings; on macOS also reports of system crashes and the names of virtual machines. It does not open your documents, photos, messages, passwords or browser."}},
	{T{"بيحفظ إيه", "What it keeps"},
		T{"على جهازك بيحفظ: اللغة، وتاريخ موافقتك على الشروط، واختياراتك، والحلول اللي اتجرّبت، والملفات اللي نزّلها، ونسخ احتياطية من ملفات الإقلاع. النسخة الاحتياطية فيها رقم السيريال اللي في الـ EFI بتاعك. وعلى الفلاشة بيكتب ملفات الإقلاع، ودليل، ووصف لقطع جهازك عشان رسالة الذكاء الاصطناعي.",
			"On your computer it keeps your language, the date you accepted the terms, your choices, which solutions were tried, the files it downloaded and backups of the boot files. A backup holds the serial number that is in your EFI. On the USB drive it writes the boot files, a guide and a description of your parts for the AI message."}},
	{T{"إيه اللي بيخرج على النت", "What goes over the internet"},
		T{"لما HackFix يحتاج ملف، أو يشوف لو فيه حلول ونسخ أحدث، بيطلبه من GitHub أو Apple أو Ubuntu. زي أي تنزيل، الموقع بيشوف عنوان الـ IP بتاعك ووقت الطلب. مفيش مع الطلب أي حاجة عنك أو عن جهازك، ماعدا رقم موديل ماك بيتبعت لسيرفر Apple عشان يختار نسخة ماك الصح.",
			"When HackFix needs a file, or looks for newer solutions and versions, it asks GitHub, Apple or Ubuntu for it. As with any download, that site sees your IP address and the time. Nothing about you or your computer goes along, except the number of a Mac model, by which Apple's server chooses the right macOS."}},
	{T{"رسالة الذكاء الاصطناعي", "The message for an AI"},
		T{"بتتكتب لما تطلبها بس. فيها قطع جهازك، والحلول اللي اتجرّبت، والكلام اللي كتبته انت. مفيهاش سيريالات ولا اسمك. انت اللي بتنسخها وتبعتها، وبعدها بتمشي عليها سياسة الخدمة اللي بعتّها لها.",
			"It is written only when you ask for it. It holds your parts, the solutions that were tried and what you typed yourself, but no serial numbers and not your name. You copy and send it yourself, and from then on the rules of the service you send it to apply."}},
	{T{"لو بعت مشكلة على GitHub", "If you report a problem on GitHub"},
		T{"أي حاجة تكتبها هناك بيشوفها كل الناس، وبتمشي عليها سياسة الخصوصية بتاعة GitHub. ماترفعش فولدر الـ EFI ولا نسخة احتياطية، لأن فيهم رقم سيريال.",
			"What you write there is public, and GitHub's own privacy statement applies to it. Do not upload your EFI folder or a backup, because they hold a serial number."}},
	{T{"برامج ناس تانية", "Programs made by others"},
		T{"البرامج اللي HackFix بينزّلها أو بيفتحها، زي macOS وBoot Camp وHeliPort وAsahi Linux، ليها سياسات خصوصية بتاعتها.",
			"Programs that HackFix downloads or opens, such as macOS, Boot Camp, HeliPort and Asahi Linux, have privacy policies of their own."}},
	{T{"تمسح كل حاجة إزاي", "How to delete everything"},
		T{"امسح البرنامج، وامسح الفولدر بتاعه: على الويندوز %LocalAppData%\\HackFix، وعلى الماك ‎~/Library/Application Support/HackFix. لو استخدمت «رجّع» لأي إعداد للنظام الأول، مش هيفضل منه حاجة. مفيش نسخة تانية في أي مكان.",
			"Delete the program and its folder: %LocalAppData%\\HackFix on Windows, ~/Library/Application Support/HackFix on macOS. If you first press Undo for every system change, nothing of it remains. There is no other copy anywhere."}},
	{T{"حقوقك وأسئلتك", "Your rights and questions"},
		T{"اللي عملوا HackFix مش بيوصلهم أي بيانات شخصية، لا منك ولا من الأطفال ولا من أي حد، فمفيش عندهم حاجة تتراجع أو تتصلّح أو تتمسح. كل حاجة في إيدك على جهازك. لو عندك سؤال، اكتبه في صفحة المشروع على GitHub.",
			"No personal data reaches the people who make HackFix, neither yours nor that of children or anyone else, so they hold nothing that could be looked up, corrected or erased. Everything is in your hands, on your own computer. Questions can be asked on the project's page on GitHub."}},
	{T{"لو السياسة اتغيرت", "If this policy changes"},
		T{"لو اتغيرت في حاجة مهمة، البرنامج هيعرضها عليك ويسألك تاني قبل ما تكمّل. لو فيه فرق بين اللغات، النسخة الإنجليزي هي المرجع.",
			"If it changes in a way that matters, the program shows it and asks you again before you go on. If the languages differ, the English text applies."}},
}
