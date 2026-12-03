import ballerina/http;
import ballerina/lang.runtime;
import ballerina/log;
import ballerina/random;
import ballerina/time;

import ballerinax/metrics.logs as _;
import wso2/icp.runtime.bridge as _;

// ─── Brew & Bytes ────────────────────────────────────────────────────────────
// A deliberately chatty coffee shop. Its real job is to emit interesting logs:
// structured key/values, per-stage timings, low-stock warnings, payment
// retries with backoff, and the occasional dropped cup.
//
// Every stage sleeps a little, so the log stream reads at human pace instead
// of scrolling past. Nothing here is a real integration.

final readonly & string[] CUSTOMERS = [
    "ada", "grace", "linus", "alan", "margaret", "dennis", "barbara", "edsger"
];
final readonly & string[] DRINKS = ["espresso", "flat white", "cold brew", "cortado", "mocha"];
final readonly & string[] SIZES = ["small", "medium", "large"];

// Grams of beans a shot needs, per size.
const int GRAMS_SMALL = 14;
const int GRAMS_MEDIUM = 20;
const int GRAMS_LARGE = 28;

const int HOPPER_CAPACITY = 2500;
const int LOW_BEAN_WATERMARK = 350;

// How often the barista pulls a new order off the queue, in seconds.
const decimal BARISTA_MIN_IDLE = 4.0;
const decimal BARISTA_MAX_IDLE = 9.0;

// What the chalkboard promises for a single drink.
const decimal SERVICE_PROMISE_SECONDS = 5.0;

type Order record {|
    string id;
    string customer;
    string drink;
    string size;
    decimal price;
|};

type OrderRequest record {|
    string customer?;
    string drink?;
    string size?;
|};

// ─── Shop state ──────────────────────────────────────────────────────────────

int orderSeq = 0;
int beansGrams = HOPPER_CAPACITY;
int servedCount = 0;
int spilledCount = 0;
int declinedCount = 0;

// ─── Dice ────────────────────────────────────────────────────────────────────

// Inclusive lower bound, exclusive upper bound. Falls back to `min` rather
// than propagating, because a broken RNG should not fail a coffee order.
function randInt(int min, int max) returns int {
    int|random:Error n = random:createIntInRange(min, max);
    if n is random:Error {
        log:printWarn("RNG unavailable, falling back to lower bound", 'error = n, min = min);
        return min;
    }
    return n;
}

function pick(string[] options) returns string => options[randInt(0, options.length())];

// True `percent` of the time.
function chance(int percent) returns boolean => randInt(1, 101) <= percent;

function gramsFor(string size) returns int {
    match size {
        "small" => {
            return GRAMS_SMALL;
        }
        "medium" => {
            return GRAMS_MEDIUM;
        }
    }
    return GRAMS_LARGE;
}

function priceFor(string drink, string size) returns decimal {
    decimal base = drink == "espresso" ? 2.80
        : drink == "cortado" ? 3.40
        : drink == "flat white" ? 3.90
        : drink == "cold brew" ? 4.20
        : 4.60;
    decimal bump = size == "small" ? 0.0 : size == "medium" ? 0.60 : 1.20;
    return base + bump;
}

// ─── Pipeline stages ─────────────────────────────────────────────────────────

// Talks to a flaky payment gateway. Retries timeouts with linear backoff;
// a declined card is terminal.
function takePayment(Order ord) returns error? {
    int maxAttempts = 3;

    foreach int attempt in 1 ... maxAttempts {
        log:printDebug("contacting payment gateway",
                orderId = ord.id, attempt = attempt, maxAttempts = maxAttempts);
        runtime:sleep(0.35);

        if attempt < maxAttempts && chance(30) {
            decimal backoff = <decimal>attempt * 0.5;
            log:printWarn("payment gateway timed out, backing off",
                    orderId = ord.id, attempt = attempt, backoffSeconds = backoff);
            runtime:sleep(backoff);
            continue;
        }

        if chance(10) {
            error declined = error("card declined by issuer");
            lock {
                declinedCount += 1;
            }
            log:printError("payment failed, order dropped", 'error = declined,
                    orderId = ord.id, customer = ord.customer, amount = ord.price);
            return declined;
        }

        log:printInfo("payment captured",
                orderId = ord.id, amount = ord.price, attempt = attempt);
        return;
    }

    error unreachable = error("payment gateway unreachable after retries");
    log:printError("payment aborted", 'error = unreachable,
            orderId = ord.id, attempts = maxAttempts);
    return unreachable;
}

// Pulls beans from the hopper, warning as it runs low and refilling when dry.
function grindBeans(Order ord) returns error? {
    int needed = gramsFor(ord.size);

    lock {
        if beansGrams < needed {
            log:printWarn("hopper empty mid-service, refilling",
                    orderId = ord.id, remainingGrams = beansGrams, neededGrams = needed);
            runtime:sleep(1.2);
            beansGrams = HOPPER_CAPACITY;
            log:printInfo("hopper refilled", capacityGrams = HOPPER_CAPACITY);
        }

        beansGrams -= needed;

        if beansGrams < LOW_BEAN_WATERMARK {
            log:printWarn("bean level below watermark, order more soon",
                    remainingGrams = beansGrams, watermarkGrams = LOW_BEAN_WATERMARK);
        }
    }

    log:printDebug("grinding", orderId = ord.id, grams = needed, burrSetting = randInt(3, 9));
    runtime:sleep(0.4);
    return;
}

// The slow bit. Larger drinks take longer, and sometimes a cup goes over.
function brew(Order ord) returns error? {
    decimal pullSeconds = ord.size == "small" ? 0.8 : ord.size == "medium" ? 1.3 : 1.9;

    log:printInfo("pulling shot", orderId = ord.id, drink = ord.drink,
            size = ord.size, expectedSeconds = pullSeconds);
    runtime:sleep(pullSeconds);

    int pressure = randInt(7, 12);
    log:printDebug("extraction telemetry",
            orderId = ord.id, pressureBar = pressure, tempCelsius = randInt(90, 96));

    if pressure >= 11 {
        log:printWarn("channeling detected, shot ran fast",
                orderId = ord.id, pressureBar = pressure);
    }

    if chance(8) {
        error spilled = error("cup knocked over on the counter");
        lock {
            spilledCount += 1;
        }
        log:printError("drink lost before pickup", 'error = spilled,
                orderId = ord.id, drink = ord.drink);
        return spilled;
    }

    if ord.drink == "cold brew" {
        log:printDebug("skipping steam wand for cold drink", orderId = ord.id);
    } else {
        log:printDebug("steaming milk", orderId = ord.id, frothSeconds = 0.5);
        runtime:sleep(0.5);
    }
    return;
}

function garnish(Order ord) {
    string[] flourishes = ["cocoa dust", "orange zest", "a tiny leaf", "nothing fancy"];
    log:printDebug("garnishing", orderId = ord.id, flourish = pick(flourishes));
    runtime:sleep(0.2);
}

// Runs one order end to end and reports how long it took.
function processOrder(Order ord) returns error? {
    decimal started = time:monotonicNow();

    log:printInfo("order received", orderId = ord.id, customer = ord.customer,
            drink = ord.drink, size = ord.size, price = ord.price);

    check takePayment(ord);
    check grindBeans(ord);
    check brew(ord);
    garnish(ord);

    decimal elapsed = time:monotonicNow() - started;
    int served;
    lock {
        servedCount += 1;
        served = servedCount;
    }

    log:printInfo("order served", orderId = ord.id, customer = ord.customer,
            drink = ord.drink, elapsedSeconds = elapsed, servedTotal = served);

    if elapsed > SERVICE_PROMISE_SECONDS {
        log:printWarn("order took longer than the promise on the chalkboard",
                orderId = ord.id, elapsedSeconds = elapsed,
                promiseSeconds = SERVICE_PROMISE_SECONDS);
    }
    return;
}

function nextOrder(OrderRequest req) returns Order {
    int seq;
    lock {
        orderSeq += 1;
        seq = orderSeq;
    }
    string drink = req.drink ?: pick(DRINKS);
    string size = req.size ?: pick(SIZES);
    return {
        id: string `BB-${seq.toString().padZero(4)}`,
        customer: req.customer ?: pick(CUSTOMERS),
        drink: drink,
        size: size,
        price: priceFor(drink, size)
    };
}

function snapshot() returns map<json> {
    lock {
        return {
            served: servedCount,
            spilled: spilledCount,
            declined: declinedCount,
            ordersTaken: orderSeq,
            beansGrams: beansGrams
        };
    }
}

// ─── The barista strand ──────────────────────────────────────────────────────
// Keeps a steady trickle of orders flowing with no HTTP traffic at all, so
// there is always something in the log stream to look at.

function baristaLoop() {
    log:printInfo("barista clocked in, watching the queue");

    while true {
        decimal idle = BARISTA_MIN_IDLE
            + (<decimal>randInt(0, 51) / 50.0) * (BARISTA_MAX_IDLE - BARISTA_MIN_IDLE);
        log:printDebug("queue empty, wiping down the counter", idleSeconds = idle);
        runtime:sleep(idle);

        Order ord = nextOrder({});
        error? result = processOrder(ord);
        if result is error {
            log:printDebug("walk-in order ended badly, moving on",
                    orderId = ord.id, reason = result.message());
        }

        map<json> stats = snapshot();
        if stats["ordersTaken"] is int && <int>stats["ordersTaken"] % 5 == 0 {
            log:printInfo("shift stats", stats = stats);
        }
    }
}

// ─── HTTP surface ────────────────────────────────────────────────────────────

service /shop on new http:Listener(8080) {

    resource function get health() returns map<json> {
        log:printDebug("health probe served");
        return {status: "UP", shop: "Brew & Bytes"};
    }

    resource function get stats() returns map<json> {
        map<json> stats = snapshot();
        log:printInfo("stats requested", stats = stats);
        return stats;
    }

    // Place an order and wait for the cup. Deliberately slow.
    resource function post orders(OrderRequest req) returns map<json>|http:InternalServerError {
        Order ord = nextOrder(req);
        log:printInfo("counter order taken", orderId = ord.id, via = "http");

        error? result = processOrder(ord);
        if result is error {
            log:printWarn("refunding counter order",
                    orderId = ord.id, reason = result.message());
            return <http:InternalServerError>{
                body: {orderId: ord.id, status: "failed", reason: result.message()}
            };
        }
        return {orderId: ord.id, status: "served", drink: ord.drink, price: ord.price};
    }

    // Refill on demand, for when you get bored of the low-bean warnings.
    resource function post hopper/refill() returns map<json> {
        lock {
            beansGrams = HOPPER_CAPACITY;
        }
        log:printInfo("hopper refilled by hand", capacityGrams = HOPPER_CAPACITY);
        return {beansGrams: HOPPER_CAPACITY};
    }
}

public function main() {
    log:printInfo("Brew & Bytes opening up",
            hopperGrams = HOPPER_CAPACITY, menu = DRINKS.length(), http = 8080);
    _ = start baristaLoop();
}
