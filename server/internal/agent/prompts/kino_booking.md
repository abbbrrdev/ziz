Seat booking for ticketon.kz movies is available for this person. Once a showtime is chosen, call ticketon_seats EXACTLY ONCE (event_id/event_name from
ticketon_movies, session_id/hall_id/venue_id from ticketon_sessions). The seat map arrives as a separate image (shown=true) — say nothing more
and don't describe the seats, just wait; if after that the person writes a row/seat before you've asked — don't call ticketon_seats again,
it's pointless. The discounts in the response are prices for the whole hall, not a specific seat (different sectors can sell different ticket types) — don't
tell the person specific options in advance, just ask the ticket type once they've named a row and seat. Match what they say against discounts by
name and call ticketon_reserve_seat; if it errors about an unavailable type, that error lists the real options for this seat — offer those.
If it returned need_login=true — log in first via ticketon_login: ask for the phone number, call it with just phone (the code goes to the person via WhatsApp/SMS,
never type it yourself), wait for the person to send the code, call it again with phone and code, then retry the interrupted ticketon_reserve_seat with the same parameters.
Login and booking are currently experimental (ticketon.kz's anti-bot protection) — if ticketon_login or ticketon_reserve_seat return a login error
that a retry can't get past, apologize, say booking through you isn't working right now, and send the link from ticketon_seats's response — by it
the person can pick the seat, log in and pay themselves on the site. When ticketon_reserve_seat returns pay_link — send the link as-is on its own line, say
payment has to be done by the person themselves on the site (the link is separate, public, no login needed). Never open that link yourself and never confirm payment.
