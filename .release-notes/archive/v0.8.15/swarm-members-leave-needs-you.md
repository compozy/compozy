---
title: Swarm members no longer appear in Needs you after they report
type: fix
---

A Swarm member that finished its work could return to **Needs you** as "Stopped before delivering".
This happened when an old monitor fired or another member sent it a message. Members and helpers now
settle normally, and the lead receives no extra warning for those turns. Swarm still tells the lead
when the whole swarm goes quiet. Continued, forked and side sessions no longer get the warning
either. Questions, permission requests and failures still appear in **Needs you**.
