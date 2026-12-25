
const S={
 scan:['افحص تاني','Scan again'],scanning:['بيفحص…','Scanning…'],report:['انسخ التقرير','Copy report'],quit:['إغلاق','Quit'],lang:['اللغة','Language'],inp:['الكيبورد','Input'],
 bad:['مشكلة','Problem'],warn:['انتبه','Check'],ok:['سليم','Good'],info:['معلومة','Note'],
 fix:['صلّح دلوقتي','Fix now'],pick:['أضف للإصلاح','Add to fixes'],guide:['افتح الدليل','Open guide'],
 needs:['محتاج تتصلّح','Needs attention'],good:['شغال كويس','Working'],notes:['معلومات واختيارات','Notes and options'],test:['تجريبي','Experimental'],
 symH:['مش لاقي مشكلتك؟ دوّر عليها','Not listed? Look it up'],symP:['فيه {1} مشكلة هنا، كل واحدة ليها حل أو بديل. اكتب اللي بيحصل، أو كلمة من آخر كلام ظهر على الشاشة، أو اختار النوع.','{1} problems are listed here, each with a solution or a way around it. Type what happens, a word from the last text on the screen, or pick a category.'],q:['مثلًا: شاشة سودا، EXITBS، البلوتوث','For example: black screen, EXITBS, Bluetooth'],nores:['مفيش نتيجة. جرّب كلمة أقصر.','Nothing found. Try a shorter word.'],
 book:['لابتوب','Laptop'],desk:['مكتبي','Desktop'],chosen:['الإصلاحات المختارة','Chosen fixes'],nochosen:['لسه ماخترتش إصلاحات. اختارها من النتايج أو من قايمة كل الإصلاحات.','No fixes chosen yet. Pick them from the results or from the list of all fixes.'],go:['راجع الإصلاحات المختارة ({1})','Review chosen fixes ({1})'],
 doc:['مشاكل لقيتها جوه الـ EFI','Problems found inside this EFI'],docok:['مفيش مشاكل ظاهرة جوه الـ EFI ده.','No problems found inside this EFI.'],gen:['لو سبت الـ layout فاضي هيستخدم الرقم الموجود في الـ EFI، ولو مفيش هيشتغل بالوضع العام.','If you leave the layout empty, it uses the one already in your EFI, or its generic mode if there is none.'],
 other:['الجهاز اللي عايز تصلّحه مش بيقوم؟ وصّل الهارد أو فلاشة الإقلاع بتاعته هنا، واختار الـ EFI بتاعها من القايمة. وقتها الإصلاحات اللي بتعتمد على نوع الجهاز (زي كارت الشاشة) هتتحسب على الجهاز ده، فماتستخدمهاش لجهاز مختلف.','Is the machine you want to fix not starting? Connect its disk or boot USB here and choose its EFI from the list. Fixes that depend on hardware, such as graphics, are worked out for the machine HackFix is running on, so don\'t use those for a different one.'],
 sys:['النظام','System'],
 lead:['HackFix فحص جهازك وعارف كل قطعة محتاجة إيه. كل تعديل بياخد له نسخة احتياطية الأول.','HackFix has checked your machine and knows what each part needs. Every change is backed up first.'],
 clean:['مفيش مشاكل ظاهرة','No problems found'],count:['{1} حاجات محتاجة تبص عليها','{1} things to look at'],
 one:['حاجة واحدة محتاجة تبص عليها','1 thing to look at'],
 efi:['إصلاحات الإقلاع (EFI)','Boot fixes (EFI)'],efiT:['دي بتتكتب على قسم الـ EFI وبتشتغل بعد إعادة التشغيل. خلي عندك فلاشة إقلاع شغالة قبل ما تبدأ.','These are written to the EFI partition and take effect after a restart. Keep a working boot USB at hand.'],
 open:['افتح الـ EFI','Open EFI'],opened:['مفتوح','Open'],booted:['ده اللي الجهاز قام منه','booted from this one'],none:['مفيش قسم EFI ظاهر','No EFI partition found'],
 upd:['حدّث الكيكستات المعروفة لآخر نسخة','Update known kexts to the latest version'],
 rep:['مشاكل في config.plist هتتصلّح مع أي تعديل','config.plist problems that any change will also repair'],
 blk:['مشاكل لازم تتحل يدوي الأول','Problems you must solve by hand first'],
 prev:['اعرض التعديلات','Preview changes'],apply:['طبّق التعديلات','Apply changes'],will:['اللي هيتغير','What will change'],files:['الملفات','Files'],
 nochg:['مفيش حاجة هتتغير','Nothing to change'],busy:['ثواني…','Working…'],
 done:['تم. اعمل إعادة تشغيل عشان التعديل يشتغل. لو حصلت مشكلة، ارجع هنا واختار النسخة الاحتياطية.','Done. Restart to use the changes. If something goes wrong, restore the backup from here.'],
 live:['تم','Done'],tap:['تم. اعمل تسجيل خروج ودخول عشان يشتغل.','Done. Log out and back in for it to take effect.'],
 boot:['تم. اعمل إعادة تشغيل دلوقتي عشان ماك يبني الإعدادات من جديد.','Done. Restart now so macOS can rebuild the settings.'],
 back:['النسخ الاحتياطية','Backups'],rest:['ارجع للنسخة دي','Restore'],openFirst:['افتح نفس قسم الـ EFI الأول عشان ترجع لنسخة.','Open the same EFI partition first to restore a backup.'],
 undo:['إرجاع إعدادات النظام','Undo system changes'],undoB:['رجّع','Undo'],codec:['كارت الصوت','Audio codec'],layout:['الـ layout','Layout'],choose:['اختار…','Choose…'],
 copied:['التقرير اتنسخ. مفيهوش أرقام سيريال.','Report copied. It contains no serial numbers.'],close:['تمام','OK'],bye:['التطبيق اتقفل. تقدر تقفل الصفحة.','HackFix has quit. You can close this page.'],
 choices:['اختياراتك','Your choices'],choicesT:['نفس الاختيارات اللي بتظهر وقت بناء الـ EFI. غيّر اللي عايزه وبعدين اعرض التعديلات.','The same choices shown while building the EFI. Change what you like, then preview.'],adv:['إعدادات متقدمة','Advanced settings'],on:['مفتوح','On'],off:['مقفول','Off'],
 ai:['اسأل الذكاء الاصطناعي','Ask an AI'],aiT:['HackFix هيكتب رسالة فيها مواصفات جهازك، وكل حاجة ضافها، والمشكلة اللي وقفت فيها. ابعتها لـ Claude أو أي نموذج تاني وهيكمّل معاك من مكان ما وقفت. الرسالة مفيهاش أرقام سيريال ولا اسمك.','HackFix writes a message with your hardware, everything it added, and where you are stuck. Send it to Claude or any other model and it takes over from there. The message holds no serial numbers and no name.'],
 aiW:['وقفت فين؟','Where are you stuck?'],aiD:['اكتب اللي بيحصل بالظبط، وآخر كلام ظهر على الشاشة','Describe exactly what happens and the last text on the screen'],aiMake:['اكتب الرسالة','Write the message'],aiMsg:['الرسالة جاهزة. انسخها وابعتها، ولو معاك صورة للشاشة ابعتها معاها.','The message is ready. Copy and send it, with a photo of the screen if you have one.'],copy:['انسخ','Copy'],copied2:['اتنسخت. الصقها في المحادثة.','Copied. Paste it into the chat.'],openAI:['افتح Claude','Open Claude'],
 aiA:['لو الرد فيه جزء بيبدأ بكلمة HACKFIX، الصق الرد هنا','If the answer has a part starting with HACKFIX, paste the answer here'],aiRead:['اقرا التعديلات','Read the changes'],aiGot:['التعديلات ظاهرة هنا. راجعها قبل ما تطبّق.','The changes are shown here. Review them before applying.'],aiOpen:['هيطلب الباسورد بتاعك عشان يقرا الـ EFI ويكتب الرسالة كاملة.','It asks for your password so it can read the EFI and write the full message.'],
 mv:['انقل الـ EFI للهارد','Move the EFI to the disk'],mvTo:['الهارد','Disk'],mvT:['الـ EFI ده على فلاشة. انقله لهارد الجهاز عشان يقوم من غيرها. ده اللي هيحصل:','This EFI is on a USB drive. Move it to the internal disk so the machine starts without it. What happens:'],
 mvL:[['EFI/OC و EFI/BOOT/BOOTx64.efi بيتنسخوا على قسم الـ EFI بتاع الهارد ويتراجعوا.','لو فيه OpenCore قديم هناك، بياخد له نسخة احتياطية الأول.','ملفات الويندوز (EFI/Microsoft) مش بتتلمس، والفلاشة بتفضل زي ما هي.','OpenCore بيسجّل نفسه في قايمة الـ BIOS أول مرة تقوم من الهارد.'],['EFI/OC and EFI/BOOT/BOOTx64.efi are copied to the EFI partition of the disk and checked.','An older OpenCore there is backed up first.','The Windows files (EFI/Microsoft) are not touched, and the USB drive stays as it is.','OpenCore adds itself to the BIOS boot list the first time you start from the disk.']],
 mvDone:['تم. اعمل إعادة تشغيل، وشيل الفلاشة، وافتح قايمة الإقلاع واختار الهارد. بعد أول مرة هتلاقي OpenCore في القايمة لوحده. لو ماظهرش أو الويندوز فتح على طول، قوم من الفلاشة تاني وارجع للويندوز وافتح HackFix ودوس «وقفت؟».','Done. Restart, unplug the USB drive, open the boot menu and choose the disk. After the first time OpenCore is listed by itself. If it does not show or Windows starts at once, go back to Windows, open HackFix and press Stuck?'],
 lost:['التطبيق مش شغال. افتحه تاني.','HackFix is not running. Open it again.'],
};
S.apple=['عندك جهاز Apple حقيقي؟ ويندوز ولينكس عليه، والرجوع للماك','Have a real Apple computer? Windows and Linux on it, and back to macOS'];
S.doneUsb=['تم، والتعديلات اتكتبت على الفلاشة. جرّب تقوم منها دلوقتي.','Done. The changes are on the drive; try starting from it now.'];
Object.assign(S,{
 terms:['شروط الاستخدام','Terms of use'],priv:['سياسة الخصوصية','Privacy policy'],termsT:['اقراها مرة واحدة قبل ما تبدأ. HackFix مش هيفحص ولا يغيّر أي حاجة قبل ما توافق.','Read them once before you start. HackFix checks and changes nothing until you agree.'],agree:['قريت الشروط وسياسة الخصوصية وموافق عليهم','I have read the terms and the privacy policy and agree to them'],enter:['ادخل HackFix','Enter HackFix'],
 pro:['للمحترفين','For experts'],proT:['لو عارف إنت بتعمل إيه: كل اختيار وكل إصلاح لوحده. مش محتاجه عشان جهازك يشتغل.','Every choice and every fix on its own, if you know what you are doing. You do not need this to get your machine running.'],
 what:['إيه اللي مش شغال؟','What does not work?'],whatT:['دوس على اللي شايفه. HackFix هيجرّب الحل المناسب لجهازك، ولو مانفعش هيجرّب اللي بعده.','Press what you see. HackFix tries the solution that suits your machine, and the next one if that does not help.'],
 firstT:['بص على دول الأول','Check these first'],wordT:['آخر كلام على الشاشة فيه حاجة من دول؟','Does the last text on the screen hold one of these?'],
 tryIt:['خلي HackFix يجرّب حل','Let HackFix try a solution'],backTo:['رجوع','Back'],beep:['شغّل صوت تجربة','Play a test sound'],
 didT:['HackFix غيّر حاجة في الـ EFI','HackFix changed something in the EFI'],nowT:['HackFix جرّب حل، وشغال دلوقتي','HackFix tried a solution, and it is active now'],
 again1:['شيل الفلاشة من الويندوز بأمان، واعمل إعادة تشغيل وقوم منها. لو المشكلة لسه موجودة، ارجع هنا ودوس «لسه».','Eject the drive safely, restart and start from it. If the problem is still there, come back here and press Still broken.'],
 again2:['اعمل إعادة تشغيل وجرّب. لما ترجع وتفتح HackFix هيسألك المشكلة اتحلت ولا لأ.','Restart and see. When you open HackFix again, it asks whether the problem is gone.'],now2:['جرّب دلوقتي. اتحلت؟','See now. Is it solved?'],
 yes:['اتحلت','It works'],nope:['لسه، جرّب اللي بعده','Still broken, try the next one'],nopeN:['لسه، جرّب اللي بعده (فاضل {1})','Still broken, try the next one ({1} left)'],
 lastT:['آخر مرة جرّبنا حل لـ «{1}». المشكلة اتحلت؟','Last time we tried a solution for “{1}”. Is it solved?'],
 details:['التفاصيل','Details'],endT:['الحلول الجاهزة خلصت','No ready solution is left'],restart0:['جرّبهم من الأول','Try them all again'],toAI:['اكتب رسالة للذكاء الاصطناعي','Write a message for an AI'],
 undoLast:['رجّع آخر تعديل','Undo the last change'],undone:['آخر تعديل رجع زي ما كان. اعمل إعادة تشغيل.','The last change was taken back. Restart.'],great:['تمام. التعديل هيفضل موجود.','Good. The change stays.'],
 stop:['إلغاء','Cancel'],allF:['كل الإصلاحات ({1})','All fixes ({1})'],gBoot:['وقت الفتح والتسطيب','While starting and installing'],gMac:['وماك شغال','While macOS is running'],moreT:['معلومات أكتر عن المشكلة دي','More about this problem'],doIt:['يلا','Go ahead'],skip:['فوّت الحل ده','Skip this one'],bootT:['HackFix جرّب حل. اعمل إعادة تشغيل وشوف.','HackFix tried a solution. Restart and see.'],inMac:['الجزء ده بيتعمل وماك شغال: افتح نسخة الماك من HackFix (موجودة على الفلاشة) ودوس على نفس المشكلة.','This part is done while macOS runs: open the Mac edition of HackFix, which is on the USB drive, and press the same problem.'],
 onUsb:['الحل بيتكتب على فلاشة الإقلاع. قوم منها، ولو المشكلة اتحلت دوس «انقله للهارد» في نسخة الماك.','The solution is written to the boot drive. Start from it, and if the problem is gone, press Move it to the disk in the Mac edition.'],phase:['خطوة {1} من {2}','Step {1} of {2}'],one1:['جرّب الحل ده','Try this fix'],
 know:['قايمة الحلول محدّثة لحد {1}','List of solutions last updated {1}'],newApp:['نزلت نسخة أحدث من HackFix ({1})','A newer HackFix is out ({1})'],
});
const E={cancelled:['اتلغى، ومفيش حاجة اتغيرت.','Cancelled. Nothing changed.'],'ERR mount':['معرفتش أفتح قسم الـ EFI.','Could not mount the EFI partition.'],'ERR no-opencore':['القسم ده مفيهوش OpenCore. جرّب قسم تاني.','No OpenCore on this partition. Try another.'],'ERR space':['مفيش مساحة كفاية على قسم الـ EFI. مفيش حاجة اتغيرت.','Not enough space on the EFI partition. Nothing changed.'],'ERR changed-since-scan':['الـ EFI اتغير من برّه التطبيق. افتحه تاني.','The EFI changed outside HackFix. Open it again.'],'ERR source':['ملفات OpenCore ناقصة في القسم ده (OpenCore.efi أو BOOTx64.efi).','OpenCore files are missing on this partition (OpenCore.efi or BOOTx64.efi).'],'ROLLED BACK':['حصل خطأ والملفات القديمة رجعت مكانها.','Something failed and the original files were put back.'],'nothing to change':['مفيش فرق بين النسخة دي والموجود.','That backup matches what is installed.'],'different EFI':['النسخة دي بتاعة قسم EFI تاني.','That backup belongs to another EFI partition.'],'checksum mismatch':['ملف منزّل بصمته غلط، فاترفض. جرّب تاني.','A download failed its checksum and was rejected. Try again.'],'dial tcp':['مفيش إنترنت، ولازم أنزّل ملفات للإصلاح ده.','No internet, and this fix needs a download.']};
const G={Boot:['الإقلاع والتسطيب','Boot & install'],Display:['الشاشة','Display'],Audio:['الصوت','Audio'],Input:['الكيبورد والتاتش','Keyboard & touchpad'],Battery:['الطاقة والحرارة','Power & heat'],Sleep:['النوم','Sleep'],Network:['الشبكة','Network'],'USB & storage':['USB والتخزين','USB & storage'],Apps:['البرامج والنظام','Apps & system'],Windows:['جنب الويندوز','Alongside Windows']};
let D=null,P=[],B=[],O=null,plan=null,codec=0,layout=0,cat='',dev='';const sel=new Set(),opened=new Set(),chg={};const ai={stage:'other',text:'',msg:'',ans:''};
const $=s=>document.querySelector(s),h=s=>String(s).replace(/[&<>"']/g,c=>`&#${c.charCodeAt(0)};`);
// --- Languages ---
// Texts are written in Arabic and English. Every other language is looked up
// by the English text; {1}, {2} stand for what is filled in. Go does the same
// in lang.go for the pages the app saves.
let lang={id:'ar',rtl:true,sep:'، '},LANGS=[],dict=new Map(),pats=[],memo=new Map();
const isAr=()=>lang.id==='ar',iso=x=>lang.rtl&&/[A-Za-z0-9]/.test(x)&&!/^\u2068/.test(x)?`\u2068${x}\u2069`:x;
const fill=(s,a)=>a.length?s.replace(/\{(\d)\}/g,(w,n)=>n<=a.length?iso(String(a[n-1])):w):s;
function learn(l,d){lang=l;memo.clear();dict=new Map(Object.entries(d||{}));
 pats=[...dict].filter(([k])=>/\{\d\}/.test(k)).map(([k,to])=>({n:k.replace(/\{\d\}/g,'').length,to,re:RegExp('^'+k.split(/\{\d\}/).map(x=>x.replace(/[.*+?^${}()|[\]\\]/g,'\\$&')).join('([\\s\\S]*?)')+'$')})).sort((a,b)=>b.n-a.n);
 document.documentElement.lang=l.id;document.documentElement.dir=l.rtl?'rtl':'ltr'}
// known gives the translation of a whole text, or undefined. Unless loose,
// nothing filled in may hold the end of a sentence.
function known(x,loose){let r=dict.get(x);if(r!==undefined)return r;
 for(const p of pats){const g=p.re.exec(x)?.slice(1);if(g&&(loose||!g.some(s=>s.includes('. ')))){r=fill(p.to,g.map(tr));if(!loose)dict.set(x,r);return r}}}
function tr(x){if(lang.id==='en'||!x)return x;if(x[0]===' ')return ' '+tr(x.slice(1));let r=known(x)??memo.get(x);if(r!==undefined)return r;
 // Two texts put together, such as "Name: what it is."
 for(const s of ['. ',': ',' '])for(let i=x.indexOf(s);i>0;i=x.indexOf(s,i+1)){const a=x.slice(0,i+(s==='. ')),b=x.slice(i+s.length),A=known(a),B=known(b);if(A!==undefined||B!==undefined){r=(A??tr(a))+s.slice(s==='. ')+(B??tr(b));memo.set(x,r);return r}}
 r=known(x,true)??x;memo.set(x,r);return r}
const tx=p=>isAr()?p[0]:tr(p[1]),t=(k,...a)=>fill(tx(S[k]),a),tl=k=>isAr()?S[k][0]:S[k][1].map(tr),m=x=>isAr()?x.ar:tr(x.en);
let hello=null;
async function speak(id){const r=await api('lang',{id});learn(r.lang,r.dict);picker();$('#gate')?gate():draw()}
const picker=()=>{const e=$('#lang');e.setAttribute('aria-label',S.lang[1]);e.innerHTML=LANGS.map(l=>`<option value="${l.id}" lang="${l.id}" ${l.id===lang.id?'selected':''}>${h(l.name)}</option>`).join('')};
// Every page starts here: the language, then the terms, then its own work.
async function begin(fn){const go=()=>{draw();run(null,fn);setInterval(()=>api('ping').catch(()=>{}),600000)};
 try{hello=await api('hello',{langs:[...navigator.languages]})}catch(e){return say(e.message)}
 LANGS=hello.languages;learn(hello.lang,hello.dict);picker();if(hello.agreed)return go();
 hello.go=go;document.body.classList.add('gated');gate();$('#gate h2').focus({preventScroll:true})}
const termsHTML=l=>l.map(x=>`<h3>${h(m(x.title))}</h3><p>${h(m(x.text))}</p>`).join('');
const termsFoot=()=>more('terms',t('terms'),termsHTML(hello.terms))+more('priv',t('priv'),termsHTML(hello.privacy));
function gate(){const on=$('#agree')?.checked;$('#gate')?.remove();$('#quit').textContent=t('quit');
 document.querySelector('header').insertAdjacentHTML('afterend',`<div id="gate"><h2 tabindex="-1">${t('terms')}</h2><p>${t('termsT')}</p><div class="terms" tabindex="0" role="region" aria-label="${t('terms')}">${termsHTML(hello.terms)}</div><h2>${t('priv')}</h2><div class="terms" tabindex="0" role="region" aria-label="${t('priv')}">${termsHTML(hello.privacy)}</div><label class="pick"><input type="checkbox" id="agree" ${on?'checked':''}><span>${t('agree')}</span></label><div class="row"><button id="enter" class="go big" ${on?'':'disabled'}>${t('enter')}</button></div></div>`)}
const token=location.hash.slice(1);
async function api(p,b){let r;try{r=await fetch('/api/'+p,{method:b?'POST':'GET',headers:{'X-Token':token},body:b?JSON.stringify(b):undefined})}catch{throw Error(t('lost'))}
 if(r.status===403)throw Error(t('lost'));return answer(r)}
async function answer(r){const j=await r.json();if(!r.ok||j.error&&!('running' in j)){if(j.ar)throw Error(m({ar:j.ar,en:j.error}));const k=Object.keys(E).find(k=>j.error.includes(k));throw Error(k?tx(E[k]):j.error)}return j}
function say(x){$('#msg span').textContent=x;$('#msg button').textContent=t('close');$('#msg').hidden=false}
async function run(btn,fn){const o=btn?.textContent;if(btn){btn.disabled=true;btn.textContent=t('busy')}try{await fn()}catch(e){say(e.message)}finally{if(btn?.isConnected){btn.disabled=false;btn.textContent=o}}}
const live=id=>D.fixes[id]?.live,tag=id=>D.fixes[id]?.test?`<span class="tag">${t('test')}</span>`:'',ltr=x=>/[\u0600-\u06ff]/.test(x)?'':' dir="ltr"';
const link=l=>l?`<a href="${h(l)}" target="_blank" rel="noreferrer">${t('guide')}</a>`:'';
const isAudio=id=>id==='audio'||id==='audio-26';
function act(id,name){return live(id)?`<button data-live="${h(id)}">${name||id==='restart-audio'?h(m(D.fixes[id].title)):t('fix')}</button>`:`<label class="pick"><input type="checkbox" data-fix="${h(id)}" ${sel.has(id)?'checked':''}><span>${name?h(m(D.fixes[id].title)):t('pick')}${tag(id)}</span></label>`}
const one=f=>!f.fix?'':live(f.fix)?act(f.fix):f.auto?`<small class="ok">${t(D.restart?'waitR':'allT')}</small>`:`<button data-one="${h(f.fix)}">${t('one1')}</button>`;
function item(f,simple){return `<div class="item"><span class="lvl ${f.level}">${t(f.level)}</span><div><b>${h(m(f.title))}</b>${m(f.text)?`<p${ltr(m(f.text))}>${h(m(f.text))}</p>`:''}${link(f.link)}</div><div>${simple===true?one(f):f.fix?act(f.fix):''}</div>${simple!==true&&isAudio(f.fix)&&sel.has(f.fix)?`<div class="extra row">${audio()}</div>`:''}</div>`}
function audio(){const c=D.codecs.find(c=>c.id===codec);return `<label>${t('codec')} <select data-codec=""><option value="0">${t('choose')}</option>${D.codecs.map(c=>`<option value="${c.id}" ${c.id===codec?'selected':''}>${h(c.vendor+' '+c.name)}</option>`).join('')}</select></label>`+(c?`<label>${t('layout')} <select data-layout=""><option value="0">${t('choose')}</option>${c.layouts.map(l=>`<option value="${l.id}" ${l.id===layout?'selected':''}>${l.id}${l.c?' · '+h(l.c):''}</option>`).join('')}</select></label>`:'')+(sel.has('audio-26')?`<span class="info">${t('gen')}</span>`:'')}
const more=(id,title,body)=>`<details class="more" data-d="${id}" ${opened.has(id)?'open':''}><summary>${title}</summary>${body}</details>`;
const norm=x=>x.toLowerCase().replace(/[\u064b-\u0652]/g,'').replace(/[أإآ]/g,'ا').replace(/ة/g,'ه').replace(/ى/g,'ي');
function guide(){const q=norm($('#q').value.trim());
 $('#symH').textContent=t('symH');$('#symP').textContent=t('symP',D.troubles.length);$('#q').placeholder=t('q');$('#q').setAttribute('aria-label',t('symH'));
 $('#cats').innerHTML=Object.keys(G).filter(k=>D.troubles.some(x=>x.area===k)).map(k=>`<button data-cat="${h(k)}" aria-pressed="${cat===k}">${h(tx(G[k]))}</button>`).join('');
 const words=q.split(/\s+/).filter(Boolean),name=x=>norm([x.title.ar,x.title.en,m(x.title),x.find||''].join(' ')),full=x=>name(x)+norm([...(x.first||[]),...(x.more||[]),...(x.words||[]).map(w=>w.t)].map(s=>' '+s.ar+' '+s.en+' '+m(s)).join(''));
 const all=D.troubles.filter(x=>(!cat||x.area===cat)&&words.every(w=>full(x).includes(w))),score=x=>words.filter(w=>name(x).includes(w)).length;
 $('#sym').innerHTML=!q&&!cat?'':all.length?`<div class="asks">${all.sort((a,b)=>score(b)-score(a)).map(askBtn).join('')}</div>`:`<p>${t('nores')}</p>`}
const askBtn=x=>`<button data-help="open" data-id="${h(x.id)}">${h(m(x.title))}</button>`;
const allFixes=()=>{const l=Object.keys(D.fixes).filter(k=>!live(k));return more('allf',t('allF',l.length),`<div class="opts">${l.map(k=>act(k,true)).join('')}</div>`)};
// The same editor is used while building an EFI and when changing one later.
function opt(o,now){const v=now[o.id]??o.value,id='o-'+o.id,ch=o.id in now&&now[o.id]!==o.value,T=o.title.ar===o.title.en?`<bdi dir="ltr">${h(o.title.en)}</bdi>`:h(m(o.title)),
 field=o.kind==='bool'?`<label class="pick"><input type="checkbox" id="${id}" data-opt="${h(o.id)}" ${v==='on'?'checked':''}><b>${T}</b></label>`:
 `<label for="${id}"><b>${T}</b></label>`;
 return `<div class="opt-row ${ch?'changed':''}">${field}<p>${h(m(o.text))}</p>${o.kind==='choice'?`<select id="${id}" data-opt="${h(o.id)}" ${o.choices.some(c=>/[\u0600-\u06ff]/.test(m(c.t)))?'':'dir="ltr"'}>${o.choices.map(c=>`<option value="${h(c.v)}" ${c.v===v?'selected':''}>${h(m(c.t))}</option>`).join('')}</select>`:o.kind==='text'?`<input type="text" id="${id}" data-opt="${h(o.id)}" dir="ltr" value="${h(v)}" autocomplete="off" spellcheck="false">`:''}</div>`}
const optsHTML=(l,now)=>`<div class="opts">${l.filter(o=>!o.adv).map(o=>opt(o,now)).join('')}</div>`+more('adv',t('adv'),`<div class="opts">${l.filter(o=>o.adv).map(o=>opt(o,now)).join('')}</div>`);
const optVal=x=>x.type==='checkbox'?(x.checked?'on':'off'):x.value.trim();
function aiHTML(){return `<p>${t('aiT')}</p>${O||D.windows?'':`<p class="note">${t('aiOpen')}</p>`}<label for="aiStage">${t('aiW')}</label><select id="aiStage">${(D.stages||[]).map(s=>`<option value="${s.id}" ${s.id===ai.stage?'selected':''}>${h(m(s.t))}</option>`).join('')}</select><label for="aiText">${t('aiD')}</label><textarea id="aiText">${h(ai.text)}</textarea><div class="row"><button id="aiMake" class="go">${t('aiMake')}</button></div>`+
 (ai.msg?`<label for="aiMsg">${t('aiMsg')}</label><textarea id="aiMsg" readonly>${h(ai.msg)}</textarea><div class="row"><button id="aiCopy" class="go">${t('copy')}</button><a href="https://claude.ai/new" target="_blank" rel="noreferrer">${t('openAI')}</a></div>`:'')+
 `<label for="aiAns">${t('aiA')}</label><textarea id="aiAns" dir="auto">${h(ai.ans)}</textarea><div class="row"><button id="aiRead">${t('aiRead')}</button></div>`}
async function copy(x){try{await navigator.clipboard.writeText(x)}catch{const e=$('#aiMsg');e?.select();document.execCommand('copy')}}
const ul=(a,f=m)=>`<ul>${a.map(x=>`<li>${h(f(x))}</li>`).join('')}</ul>`;
function efi(){const e=$('#efi');e.hidden=false;$('#go').hidden=!sel.size;$('#go').textContent=t('go',sel.size);
 e.innerHTML=`<h3>${t('efi')}</h3><p>${t('efiT')}</p><b>${t('chosen')}</b>${sel.size?`<div class="row">${[...sel].map(id=>act(id,true)).join('')}</div>${[...sel].some(isAudio)?`<div class="row">${audio()}</div>`:''}`:`<p>${t('nochosen')}</p>`}<div class="row"><select id="part" aria-label="EFI">${P.map(p=>`<option value="${h(p.dev)}" ${(dev?dev===p.dev:p.booted)?'selected':''}>${h(p.dev+' · '+p.disk)}${p.booted?' · '+t('booted'):''}</option>`).join('')||`<option>${t('none')}</option>`}</select><button id="open" class="${O?'':'go'}" ${P.length?'':'disabled'}>${O?t('opened')+' ✓':t('open')}</button></div>`+allFixes()+(O?'':`<p>${t('other')}</p>`)+
 (O?(O.blockers.length?`<h3 class="bad">${t('blk')}</h3>${ul(O.blockers)}`:'')+(O.repairs.length?`<h3 class="warn">${t('rep')}</h3>${ul(O.repairs)}`:'')+
 (O.findings.length?`<h3>${t('doc')}</h3>${O.findings.map(f=>item(f)).join('')}`:`<p class="ok">${t('docok')}</p>`)+
 moveHTML()+`<h3>${t('choices')}</h3><p>${t('choicesT')}</p>${optsHTML(O.options,chg)}`+
 `<label class="pick"><input type="checkbox" data-fix="update-kexts" ${sel.has('update-kexts')?'checked':''}>${t('upd')}</label><button id="prev" class="go">${t('prev')}</button>`:'')+
 (plan?`<h3 id="planH">${t('will')}</h3>${plan.files.length?ul(plan.changes)+`<b>${t('files')}</b>${ul(plan.files,x=>x)}`+(plan.blockers.length?`<h3 class="bad">${t('blk')}</h3>${ul(plan.blockers)}`:`<button id="apply" class="go">${t('apply')}</button>`):(plan.changes.length?ul(plan.changes):'')+`<p>${t('nochg')}</p>`}`:'')+
 (B.length?`<h3>${t('back')}</h3>${O?'':`<p>${t('openFirst')}</p>`}`+B.map(b=>`<div class="item"><span dir="ltr">${h(b.id.slice(0,16).replace('_',' ').replace(/-(\d\d)$/,':$1'))}</span><div><b>${h(b.disk)}</b><p>${(b.notes||[]).slice(0,4).map(n=>h(m(n))).join(lang.sep)}</p></div><button data-rest="${h(b.id)}" ${O?'':'disabled'}>${t('rest')}</button></div>`).join(''):'')}
// One long task at a time runs in the background; this shows and follows it.
let J=null,poll=0;
function bar(){if(!J||!J.running)return '';const p=J.total>0,size=J.total>5e6?` · <bdi dir="ltr">${(J.done/1e6).toFixed(0)} / ${(J.total/1e6).toFixed(0)} MB</bdi>`:'';return `<div id="job"><p>${J.phases?t('phase',J.phase,J.phases)+': ':''}<b>${h(m(J.step))}</b>${size}</p><progress ${p?`max="${J.total}" value="${J.done}"`:''}></progress><div class="row" style="margin-top:12px"><button id="stop">${t('stop')}</button></div></div>`}
// old: the page has just opened, so a finished task is old news.
async function watch(old){clearTimeout(poll);const r=await fetch('/api/job',{headers:{'X-Token':token}}).catch(()=>null);if(!r)return say(t('lost'));J=await r.json();
 if(J.running){if($('#job'))$('#job').outerHTML=bar();else draw();poll=setTimeout(watch,500);return}
 if(J.error&&old!==true)say(m(J.error));if(J.kind)await finished(J,old===true)}
// "It still does not work": the app tries one solution after another.
let H=null;const trouble=id=>D.troubles.find(x=>x.id===id);
function helpHTML(){const p=!H&&D.pending&&trouble(D.pending.id);
 if(p)return `<div class="card"><h3>${h(t('lastT',m(p.title)))}</h3>${more('what',t('details'),ul(D.pending.what||[]))}<div class="row"><button data-help="ok" class="go">${t('yes')}</button><button data-help="next">${t('nope')}</button></div></div>`;
 if(!H){const own=D.troubles.filter(x=>!x.guide),grp=b=>`<h4>${t(b?'gBoot':'gMac')}</h4><div class="asks">${own.filter(x=>!!x.boot===b).map(askBtn).join('')}</div>`;
  return `<p>${t('whatT')}</p>${grp(!!D.windows)}${grp(!D.windows)}${B.length?`<div class="row"><button data-help="undo">${t('undoLast')}</button></div>`:''}`}
 const x=trouble(H.id),r=H.res;let b='';
 const know=x.more||x.links?more('more',t('moreT'),(x.more?ul(x.more):'')+(x.links||[]).map(link).join(' ')):'',beep=/^sound/.test(x.id)&&!D.windows?`<button data-help="beep">${t('beep')}</button>`:'';
 if(H.busy)b=`<p>${t('busy')}</p>`;
 else if(!r)b=(x.first?`${x.can?`<b>${t('firstT')}</b>`:''}${ul(x.first)}`:'')+(x.end?`<p class="note">${h(m(x.end))}</p>`:'')+(D.windows&&!x.boot?`<p class="note">${t(x.mac||!x.can?'inMac':'onUsb')}</p>`:'')+(x.words?`<b>${t('wordT')}</b><div class="row chips" style="margin:8px 0 16px">${x.words.map(w=>`<button data-word="${w.id}" aria-pressed="${H.word===w.id}">${h(m(w.t))}</button>`).join('')}</div>`:'')+know+`<div class="row">${beep}${x.can?`<button data-help="next" class="go">${t('tryIt')}</button>`:`<button data-help="ai">${t('toAI')}</button>`}<button data-help="back">${t('backTo')}</button></div>`;
 else if(r.ask)b=`<p class="note">${h(m(r.ask))}</p><div class="row"><button data-help="next" data-yes="${h(r.yes)}" class="go">${t('doIt')}</button><button data-help="next" data-yes="no ${h(r.yes)}">${t('skip')}</button><button data-help="back">${t('backTo')}</button></div>`;
 else if(r.end)b=`<b>${t('endT')}</b><p>${h(m(r.end))}</p>${know}<div class="row"><button data-help="ai" class="go">${t('toAI')}</button><button data-help="again">${t('restart0')}</button><button data-help="back">${t('backTo')}</button></div>`;
 else b=`<b class="ok">${t(r.boot?'bootT':r.now?'nowT':'didT')}</b><p>${t(r.now?'now2':D.windows&&!r.boot?'again1':'again2')}</p>${more('what',t('details'),ul(r.what))}<div class="row">${r.now?beep:''}<button data-help="ok" class="go">${t('yes')}</button><button data-help="next">${r.left?t('nopeN',r.left):t('nope')}</button><button data-help="back">${t('backTo')}</button></div>`;
 return `<div class="card"><h3>${h(m(x.title))}</h3>${b}</div>`}
const helpDraw=()=>{const e=$('#help');if(e&&D)e.innerHTML=`<h3>${t('what')}</h3>`+helpHTML()};
// The server closes the EFI after each change it makes by itself.
async function fresh(){O=plan=null;clearChg();({parts:P,backups:B}=await api('efi'))}
async function aiMake(){if(!O&&P.length)await openEFI().catch(()=>{});ai.msg=(await api('ai',{stage:ai.stage,text:ai.text,lang:lang.id})).text}
async function helpDo(k,d){
 if(k==='open'){H={id:d.id,word:''};helpDraw();$('#help').scrollIntoView();return}
 else if(k==='back')H=null;
 else if(k==='beep')return api('beep',{});
 else if(k==='undo'){await api('undo-last',{});await fresh();say(t(D.windows?'doneUsb':'undone'))}
 else if(k==='ok'){await api('help/ok',{id:(H||D.pending).id});H=D.pending=null;say(t('great'))}
 else if(k==='again'){await api('help/ok',{id:H.id});H={id:H.id,word:H.word}}
 else if(k==='ai'){ai.stage=D.windows?'boot':'after';ai.text||=m(trouble(H.id).title);await aiMake();opened.add('ai');aiDraw();$('#ai').scrollIntoView();return}
 else if(k==='next'){if(!H)H={id:D.pending.id,word:D.pending.word||''};H.busy=1;helpDraw();
  try{H.res=await api('help',{id:H.id,word:H.word,yes:d.yes||''});D.pending=null;await fresh()}finally{H.busy=0;helpDraw()}}
 helpDraw()}
// Redraw without losing the keyboard position.
function keep(fn){const a=document.activeElement,box=a?.closest('#efi,#sym,#list,#cats,#ai,#step,#help,#tools')?.id,k=!a||a===document.body?'':a.id?'#'+CSS.escape(a.id):['fix','cat','codec','layout'].filter(n=>n in a.dataset).map(n=>`#${box} [data-${n}="${CSS.escape(a.dataset[n])}"]`)[0];fn();if(k)$(k)?.focus({preventScroll:true})}
document.addEventListener('click',e=>{const b=e.target.closest('button');if(!b)return;const d=b.dataset;
 if(b.closest('#msg'))$('#msg').hidden=true;
 else if(b.id==='enter')run(b,async()=>{await api('agree',{id:hello.version});$('#gate').remove();document.body.classList.remove('gated');hello.go()});
 else if(d.help)run(b,()=>helpDo(d.help,d));
 else if('word' in d){H.word=d.word;helpDraw()}
 else if(b.id==='stop')run(b,async()=>{await fetch('/api/job',{method:'DELETE',headers:{'X-Token':token}});await watch()});
 else if(b.id==='scan')run(b,()=>scan());
 else if(b.id==='go')$('#efi').scrollIntoView({behavior:matchMedia('(prefers-reduced-motion:reduce)').matches?'auto':'smooth'});
 else if(d.cat){cat=cat===d.cat?'':d.cat;keep(guide)}
 else if(b.id==='report')run(b,async()=>{const r=await api('report');await navigator.clipboard.writeText(r.text);say(t('copied'))});
 else if(b.id==='move')run(b,async()=>{await api('efi/move',{dev:$('#moveTo').value});O=plan=null;clearChg();({parts:P,backups:B}=await api('efi'));efi();aiDraw();say(t('mvDone'))});
 else if(b.id==='aiMake')run(b,async()=>{await aiMake();keep(aiDraw)});
 else if(b.id==='aiCopy')run(b,async()=>{await copy(ai.msg);say(t('copied2'))});
 else if(b.id==='aiRead')run(b,async()=>{if(!O)await openEFI();const r=await api('ai/read',{text:ai.ans});await showEFI();r.ids.forEach(i=>sel.add(i));Object.assign(chg,r.options);await preview();say([t('aiGot'),...r.notes.map(m)].join(' '))});
 else if(b.id==='quit')run(b,async()=>{await api('quit',{});document.body.innerHTML=`<main><h2>${t('bye')}</h2></main>`});
 else if(b.id==='open')run(b,()=>openEFI());
 else if(b.id==='prev')run(b,async()=>{plan=null;await preview()});
 else if(b.id==='apply')run(b,async()=>{await api('efi/apply',{});O=plan=null;sel.clear();clearChg();({parts:P,backups:B}=await api('efi'));draw();say(t(D.windows?'doneUsb':'done'))});
 else if(d.rest)run(b,async()=>{await api('efi/restore',{id:d.rest});O=plan=null;clearChg();({parts:P,backups:B}=await api('efi'));efi();say(t(D.windows?'doneUsb':'done'))});
 else if(d.live)run(b,async()=>{await api('live',{id:d.live});if(D.packages?.includes(d.live)){await watch();return}await scan();say(t({'tap-click':'tap','fn-keys':'tap',scroll:'tap','key-hold':'tap','net-reset':'boot'}[d.live]||'live'))});
 else if(d.undo)run(b,async()=>{await api('undo',{id:d.undo});await scan();say(t('live'))})});
const clearChg=()=>{for(const k in chg)delete chg[k]};
const aiDraw=()=>{const e=$('#ai');if(e&&D)e.innerHTML=more('ai',t('ai'),aiHTML())};
const movable=()=>D.windows||!O?[]:P.filter(p=>p.inside&&p.dev!==O.part.dev&&!O.part.inside);
function moveHTML(){const l=movable();return l.length?`<h3>${t('mv')}</h3><p>${t('mvT')}</p>${ul(tl('mvL'),x=>x)}<div class="row"><select id="moveTo" aria-label="${t('mvTo')}">${l.map(p=>`<option value="${h(p.dev)}">${h(p.dev+' · '+p.disk)}</option>`).join('')}</select><button id="move" class="go">${t('mv')}</button></div>`:''}
async function openEFI(){dev=$('#part')?.value||dev||P.find(p=>p.booted)?.dev||P[0]?.dev||'';O=plan=null;clearChg();O=await api('efi/open',{dev});efi();aiDraw()}
async function preview(){plan=await api('efi/plan',{ids:[...sel],codec,layout,options:chg});efi();($('#apply')||$('#planH'))?.scrollIntoView({block:'center'})}
document.addEventListener('change',e=>{const x=e.target,d=x.dataset;
 if(x.id==='agree'){$('#enter').disabled=!x.checked;return}
 if(x.id==='lang'){run(null,()=>speak(x.value));return}
 if('opt' in d){onOpt(d.opt,optVal(x),x);return}
 if(x.id==='aiStage'){ai.stage=x.value;return}
 if(d.fix){x.checked?sel.add(d.fix):sel.delete(d.fix);plan=null;keep(draw)}
 else if('codec' in d){codec=+x.value;layout=0;plan=null;keep(draw)}
 else if('layout' in d){layout=+x.value;plan=null;keep(draw)}
 else if(x.id==='part'){dev=x.value;O=plan=null;clearChg();keep(efi);keep(aiDraw)}});
document.addEventListener('input',e=>{const x=e.target;if(x.id==='q')guide();else if(x.id==='aiText')ai.text=x.value;else if(x.id==='aiAns')ai.ans=x.value});
document.addEventListener('toggle',e=>{const k=e.target.dataset?.d;if(k)e.target.open?opened.add(k):opened.delete(k)},true);
