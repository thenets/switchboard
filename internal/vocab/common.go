package vocab

import "strings"

// commonWords are words the recognizer already gets right: everyday
// English and Portuguese, and the generic words of programming talk.
// They never take a slot on the list (a hint for "the" helps nothing), and
// a single common word is never swapped (a pair "code => Claude" would
// rewrite every "code").
var commonWords = map[string]bool{}

func init() {
	for _, list := range []string{commonEnglish, commonPortuguese, commonCode} {
		for _, w := range strings.Fields(list) {
			commonWords[w] = true
		}
	}
}

// IsCommon says whether w (any case) is a common word.
func IsCommon(w string) bool { return commonWords[strings.ToLower(w)] }

const commonEnglish = `
a about above across act add added after again against age ago agree ahead air all allow almost alone along already
also although always am among an and another answer any anybody anyone anything anyway anywhere apart appear are area
aren't around as ask asked asking at away back bad bag base be became because become been before began begin behind
being believe below best better between big bit black blue body book both bottom bought box break bring brought build
built busy but buy by call called came can can't cannot car care case cause certain certainly chance change changed
check child children choose city clean clear close closed cold come coming common complete could couldn't count couple
course cover cut dark data day days dead deal dear decide deep did didn't different do does doesn't dog doing don't done
door down draw drive drop during each early easy eat either else end enough entire even evening ever every everybody
everyone everything exactly example except eye eyes face fact fair fall family far fast feel feet felt few field fight
figure fill final finally find fine finish fire first five fix fixed floor follow food for force form forward found four
free friend from front full fun game gave get gets getting give given go goes going gone good got great green ground group
grow guess had half hand happen happened happy hard has hasn't have haven't having he he's head hear heard help her here
hers herself hey hi high him himself his hit hold home hope hot hour hours house how however huge hundred i i'd i'll i'm
i've idea if important in inside instead into is isn't it it's its itself job just keep kept kind knew know known land
large last late later least leave left less let let's level life light like likely line list listen little live long
look looked looking lose lost lot lots loud love low made main make makes making man many matter may maybe me mean means
meant meet men might mind mine minute minutes miss moment money more morning most mostly move much must my myself name
near need needed needs never new next nice night nine no nobody none nor not nothing now number of off often oh ok okay
old on once one only open or order other others our ours out outside over own page paper part past pay people perhaps
person pick piece place plan play please point possible power pretty probably problem problems pull put question quick
quickly quite rather reach read ready real really reason red remember rest right room round run running said same saw say
saying says second see seem seemed seems seen send sent set seven several shall she short should shouldn't show side
simple since single sit six small so some somebody someone something sometimes somewhere soon sorry sort sound speak
start started state still stop story strange street strong such sure take taken talk tell ten than thank thanks that
that's the their them themselves then there there's these they they're thing things think third this those though thought
three through time times to today together told too took top toward town tried true try trying turn two under
understand until up upon us use used using usually very wait walk want wanted wants was wasn't watch water way we we'll
we're we've week weeks well went were weren't what what's whatever when where whether which while white who whole whom
whose why wide will wish with within without won't word words work worked working world would wouldn't write wrong
yeah year years yes yet you you'd you'll you're you've young your yours yourself zero
able account action actually address age agent already answer anyway april august available begin below between bring
button cancel cannot center chat clear click close color comment computer content continue copy correct create current
date default delete describe detail details different done double down download easy edit email empty enter error event
every exit expect explain fail failed false feature file files fine first flag folder format found friday full general
great guide happen header hello help hidden history hold home image include info information input inside install issue
item january july june keep key language last later layout left limit link load local lock log long look loop machine
march message middle mode monday month move name network new next note notes number object october online option output
over page path pause phone picture point print private project public quiet random range reason record remove reply
report request reset response restart result results return right run saturday save screen search section select server
service session setting settings share show sign size skip slow sort source space speed stack start status step stop
store string sunday support switch system table tab task tasks team test tested testing tests text thing thursday ticket
today tomorrow tool tools true tuesday type update upload user users value version video view voice wednesday window
yesterday
`

const commonPortuguese = `
a ao aos aqui as assim até bem boa bom cada coisa com como da das de dela dele deles depois desse deste dia disse do dos
e é ela ele eles em entre era essa esse esta está estão este eu faz fazer foi for isso isto já la lá mais mas me mesmo
meu minha muito na nas não nem no nos nós num numa o os ou para pela pelo por porque pra quando que quem se sem ser seu
sua são só também tem ter tá tudo um uma você vocês vai vamos ver ok tchau obrigado obrigada sim agora ainda antes
outro outra pode posso preciso quero acho sabe tipo então aí né beleza certo legal olha
`

// commonCode: words of programming talk the recognizer knows well.
const commonCode = `
api app apps array bug bugs class code commit commits config const debug deploy diff dir docs enum func function
functions git int json let main merge method null package push pull repo request script struct test tests todo var
`
