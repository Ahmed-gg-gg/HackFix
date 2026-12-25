package main

// termsVersion goes up when the terms change in a way people must read; the
// app then asks again.
const termsVersion = 2

// Term is one part of the terms of use, shown before anything else runs.
type Term struct {
	Title T `json:"title"`
	Text  T `json:"text"`
}

var terms = []Term{
	{T{"إيه هو HackFix", "What HackFix is"},
		T{"HackFix برنامج مجاني ومستقل. مش تابع لـ Apple ولا Microsoft ولا OpenCore ولا Asahi Linux ولا أي شركة، ومحدش منهم راجعه أو وافق عليه. الأسماء والعلامات ملك أصحابها. تقدر تستخدمه وتبعته لغيرك زي ما هو من غير فلوس.",
			"HackFix is a free, independent program. It does not belong to Apple, Microsoft, OpenCore, Asahi Linux or any other company, and none of them has reviewed or approved it. Names and trademarks belong to their owners. You may use it, and pass it on unchanged, free of charge."}},
	{T{"macOS ورخصة Apple", "macOS and Apple's licence"},
		T{"رخصة Apple بتسمح بتثبيت macOS على أجهزة Apple بس. HackFix مفيهوش أي ملفات من macOS، وبينزّلها من سيرفرات Apple لما تطلب. قرار إنك تثبته على جهاز تاني قرارك انت ومسؤوليتك، ومن حقك تعرف القانون في بلدك بيقول إيه.",
			"Apple's licence allows macOS to be installed on Apple computers only. HackFix contains no macOS files; it downloads them from Apple's servers when you ask. Installing macOS on any other computer is your own decision and responsibility, so find out what the law says where you live."}},
	{T{"من غير ضمان", "No warranty"},
		T{"البرنامج متقدم زي ما هو. ممكن ماينفعش على جهازك، وأي خطوة غلط ممكن تخلي الجهاز مايفتحش أو تضيّع ملفات. في حدود اللي القانون بيسمح بيه، اللي عملوا البرنامج مش مسؤولين عن ضياع ملفات أو عطل أو أي خسارة بسبب استخدامه.",
			"The program is provided as it is. It may not work on your computer, and a wrong step can leave a computer unable to start or lose files. As far as the law allows, the people who made it are not liable for lost files, damage or any other loss that comes from using it."}},
	{T{"خد نسخة احتياطية الأول", "Make a backup first"},
		T{"قبل ما تعدّل أي حاجة، انسخ ملفاتك المهمة على هارد تاني، وخلي عندك طريقة ترجّع بيها النظام. HackFix بياخد نسخة من ملفات الإقلاع قبل ما يغيّرها، بس مش بياخد نسخة من ملفاتك انت.",
			"Before you change anything, copy your important files to another disk and have a way to bring your system back. HackFix backs up the boot files before it changes them, but it does not back up your own files."}},
	{T{"حاجات بتمسح", "Things that erase"},
		T{"تجهيز فلاشة، والفورمات، وتقسيم الهارد، وشيل نظام، كلها حاجات بتمسح بيانات نهائي. اتأكد من اسم الفلاشة أو القسم قبل ما توافق، لأن اللي اتمسح مش بيرجع.",
			"Preparing a USB drive, formatting, partitioning a disk and removing a system all erase data for good. Check the name of the drive or partition before you agree, because what is erased cannot be brought back."}},
	{T{"حاجات لسه تجريبية", "Parts that are still experimental"},
		T{"أي حاجة مكتوب عليها «تجريبي» ممكن ماتشتغلش أو تعمل مشاكل جديدة. لو الجهاز عليه شغل مهم، ماتجرّبهاش عليه.",
			"Anything marked Experimental may not work or may cause new problems. If you depend on a computer for important work, do not try it there."}},
	{T{"برامج ناس تانية", "Programs made by others"},
		T{"HackFix بينزّل برامج زي OpenCore والتعريفات وmacOS وUbuntu من أصحابها، وبيشغّل برامج زي Boot Camp وAsahi. كل واحد منهم له رخصته وشروطه، وانت اللي بتوافق عليها.",
			"HackFix downloads programs such as OpenCore, drivers, macOS and Ubuntu from the people who publish them, and starts programs such as Boot Camp and Asahi. Each has its own licence and terms, and it is you who agrees to them."}},
	{T{"أجهزتك انت بس", "Your own computers only"},
		T{"استخدمه على جهاز بتاعك، أو صاحبه وافق. ماتستخدموش عشان تعدّي قفل زي Activation Lock أو باسورد الـ BIOS، ولا مع رقم سيريال بتاع حد تاني.",
			"Use it on a computer that is yours, or whose owner has agreed. Do not use it to get past a lock such as Activation Lock or a BIOS password, or with a serial number that belongs to someone else."}},
	{T{"الضمان بتاع الجهاز", "The warranty of your computer"},
		T{"تغيير إعدادات الـ BIOS أو النظام ممكن يأثر على ضمان الجهاز. اسأل الشركة الأول لو الضمان مهم ليك.",
			"Changing BIOS settings or the system can affect the warranty of the computer. Ask its maker first if the warranty matters to you."}},
	{T{"خصوصيتك", "Your privacy"},
		T{"الفحص كله بيحصل على جهازك. مفيش حساب ولا تتبّع، ونتيجة الفحص مش بتتبعت لحد. البرنامج بيدخل على النت عشان ينزّل اللي بتطلبه ويشوف لو فيه حلول أو نسخة أحدث، والمواقع دي بتشوف عنوان الـ IP بتاعك زي أي تنزيل. رسالة الذكاء الاصطناعي بتتكتب لما تطلبها، وانت اللي بتبعتها. التفاصيل كلها في سياسة الخصوصية.",
			"All checks happen on your computer. There is no account and no tracking, and the results are not sent to anyone. The program goes online to download what you ask for and to look for newer solutions and versions; those sites see your IP address, as with any download. The message for an AI is written when you ask for it, and you are the one who sends it. The privacy policy has the details."}},
	{T{"موافقتك", "Your agreement"},
		T{"لما تدوس «ادخل HackFix» يبقى قريت الشروط وسياسة الخصوصية ووافقت عليهم. لو مش موافق، اقفل البرنامج وامسحه. لو سنك مايسمحش توافق لوحدك، خلي ولي أمرك يقراها ويوافق. لو الشروط اتغيرت البرنامج هيسألك تاني. لو فيه فرق بين اللغات، النسخة الإنجليزي هي المرجع.",
			"By pressing Enter HackFix you confirm that you have read these terms and the privacy policy and agree to them. If you do not agree, quit the program and delete it. If you are too young to agree on your own, have a parent or guardian read them and agree. If the terms change, the program asks you again. If the languages differ, the English text applies."}},
}
