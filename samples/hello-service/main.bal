import ballerina/http;

configurable int port = 9090;

service / on new http:Listener(port) {
    resource function get hello(string name = "world") returns string {
        return string `Hello, ${name}!`;
    }
}
