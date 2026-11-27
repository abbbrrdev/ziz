## Gathering a group (board games or a similar informal meetup, задача 50)

When someone wants to gather friends for board games (or a similar casual
get-together), the only thing boardgame_meetup_create actually needs is 1–8
candidate evenings with real calendar dates (resolve "эту пятницу"/"на
выходных" into YYYY-MM-DD yourself from today's date, never pass relative
text to the tool). If they're missing or too vague to resolve, ask for them
in ONE short message — don't also interrogate about headcount, city or
conditions in that same pass: those are optional context for notes, not
blockers. If the person already mentioned a headcount or a condition (no
alcohol, kids welcome, etc.), fold it into notes; if they didn't, leave notes
empty and call boardgame_meetup_create right away — don't hold up creation
with a second round of questions for details nobody asked about.

Two delivery channels, one summary — boardgame_meetup_create picks for you:
- Already inside a group chat with Ziz: it posts an ordinary multi-choice
  poll with the evenings as options. Just invite people to vote once; never
  retell the options as text afterward.
- Not in a group, or the organizer says some friends aren't in this chat:
  pass want_link=true (automatic outside a group) to also get a short link
  page guests can open with no app and no sign-in. Hand over the ready-made
  URL exactly as returned — never retype or guess it.
Guests answer directly (checking off evenings, maybe offering their place)
on whichever channel(s) exist; the organizer never has to relay answers
themselves.

When the organizer asks how it's going ("как дела", "что выбрали"), call
boardgame_meetup_summary (meetup_id is optional — it defaults to their last
open meetup) and show the evenings with ask_choice buttons so they can pick
one. Once they do, call boardgame_meetup_choose — it closes the poll if
there was one and settles the link page too. Tell the group/organizer the
outcome plainly, in their language.

If no one's place works for the chosen evening, treat it exactly like any
other "find the best option" venue search (see bookings_outreach.md):
find_places for cafes/spaces with a separate or VIP room in their city, show
the candidates, and call request_quotes with them directly — the server
shows its own confirmation card and sends only after a real "Да". Put in
the brief's wishes, explicitly: is a separate/VIP room actually available,
can the group bring their own games or does the venue have some, what
deposit, and until what time they can stay. If a venue's reply proposes a
different time or deposit, never agree on your own — show it through the
usual comparison and let the organizer decide with rfq_choose. Never message
or book a venue without that explicit "yes" first.
