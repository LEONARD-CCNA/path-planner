# path-planner

Describe a project in a short file and find out when it will really finish. path-planner works out the critical path from three-point estimates, draws the Gantt chart, moves tasks so that nobody is double-booked, and says how sure you can be of the date. One Go program, for the command line or the browser.

It brings together the exercises from an ICT project management course at KCA University: PERT estimates, task links, Gantt charts, resource levelling and earned value. The example project is made up.

![Gantt chart of the example project. The critical path is red, and dotted lines show tasks moved later because the two developers were busy](docs/gantt.png)

## Try it

You need [Go](https://go.dev/dl/) 1.25 or later.

```bash
go run ./cmd/path-planner examples/clinic-app.yaml                  # a report in the terminal
go run ./cmd/path-planner examples/clinic-app.yaml -o report.html   # the same with charts
go run ./cmd/path-planner serve examples/clinic-app.yaml            # edit it in the browser
```

```text
Clinic booking app

TASK                      ESTIMATE  EXPECTED  EARLY START  EARLY FINISH  LATE START  LATE FINISH  SLACK
A Talk to the clinic      2/3/6     3.333     0            3.5           0           3.5          critical
B Agree the requirements  2/4/8     4.333     3.5          8             3.5         8            critical
C Design the screens      4/6/11    6.5       8            14.5          9.25        15.75        1.25
D Set up the database     2/3/5     3.167     8            11.25         8           11.25        critical
E Sign-in and accounts    3/5/9     5.333     11.25        16.75         12.25       17.75        1
F Booking calendar        6/9/17    9.833     11.25        21.25         11.25       21.25        critical
G Text message reminders  2/4/7     4.167     11.25        15.5          17          21.25        5.75
H Reports for the clinic  2/3/6     3.333     16.75        20.25         17.75       21.25        1
I Test everything         4/6/12    6.667     21.25        28            21.25       28           critical
J Write the user guide    3/4/6     4.167     23.75        28            23.75       28           critical
K Train the staff         fixed     2         28           30            28          30           critical

Critical path: A -> B -> D -> F -> I -> J -> K, 30 working days, to Fri 13 Mar 2026
Chance of making that: 61% by the PERT formula, 57% when every path is simulated
Allow 32 days to be 80% sure, 34.25 to be 95% sure
Watch E Sign-in and accounts: it became critical in 35% of the simulations
Watch H Reports for the clinic: it became critical in 35% of the simulations

With the people you have:
The early schedule needs up to 4 developer at once and there are 2, for 9 days
Levelled, the project takes 39 days (9 more) and ends on Thu 26 Mar 2026
  E Sign-in and accounts waits 10 days, to 3 Mar
  G Text message reminders waits 10 days, to 3 Mar
  H Reports for the clinic waits 10 days, to 10 Mar
  I Test everything waits 9 days, to 16 Mar
  J Write the user guide waits 9 days, to 18 Mar
  K Train the staff waits 9 days, to 25 Mar

At 20 Feb 2026: planned 339000, earned 202200, spent 220000
Schedule index 0.60 (behind), cost index 0.92 (over budget)
At this rate it will cost 956380 against a budget of 879000
```

## The project file

```yaml
name: Clinic booking app
start: 2026-02-02
holidays: [2026-04-03, 2026-04-06]
resources: {developer: 2, designer: 1}
tasks:
  - {id: A, name: Agree the requirements, estimate: [2, 4, 8]}
  - {id: B, name: Design the screens, estimate: [4, 6, 11], after: [A], needs: {designer: 1}}
  - {id: C, name: Booking calendar, estimate: [6, 9, 17], after: ["B:SS+2"], needs: {developer: 2}}
  - {id: D, name: Train the staff, days: 2, after: [B, C]}
```

- **`estimate`** is the optimistic, likely and pessimistic number of working days. Use `days` when there is no doubt.
- **`after`** takes all four kinds of link: finish-to-start (`B`), start-to-start (`B:SS`), finish-to-finish (`B:FF`) and start-to-finish (`B:SF`), each with a lag or an overlap in days (`B:SS+2`, `B-1`).
- **`needs`** says who a task uses for its whole length.
- Add `budget`, `spent` and `done`, with a `status_date` for the project, to get the schedule and cost indexes and a forecast of the final cost.

Every mistake in the file is listed at once, and a loop of tasks that wait for each other is named.

## How it works

1. **Estimates.** Each task's expected length is (optimistic + 4 × likely + pessimistic) ÷ 6, rounded up to a quarter of a day. Everything after that is whole-number arithmetic.
2. **Critical path.** A forward and a backward pass give each task's earliest and latest times. The gap between them is its slack.
3. **How sure.** The textbook formula looks only at the critical path, so it is too hopeful when other paths are nearly as long. The planner also runs the project 5,000 times with random durations and reports how often each task turned out to be critical.
4. **Levelling.** Finding the shortest schedule with limited people is NP-hard. The planner builds 400 schedules, first by four sensible orders and then by shuffles of them, and keeps the shortest. It stops early if one is as short as the critical path. The answer is good and repeatable, though not proven best.

## Tests

`go test ./...` checks the sums against figures worked out by hand, and then tries the rules on 500 random projects each:

- a task can slip by exactly its slack with no effect on the end, and by a quarter of a day more with some;
- a levelled schedule never uses more people than there are and never breaks a link.
