package patterns

import (
	"regexp"
	"strings"
)

// rule finds one pattern: match returns the classes showing it, least is how many it takes, unit what they are
// called (default "class").
type rule struct {
	name  string
	least int
	unit  string
	match func(*model) []*phpClass
}

// Framework names the rules know.
const (
	doctrineRepository    = `Doctrine\Bundle\DoctrineBundle\Repository\ServiceEntityRepository`
	doctrineEntityRepo    = `Doctrine\ORM\EntityRepository`
	eloquentFactory       = `Illuminate\Database\Eloquent\Factories\Factory`
	laravelFacade         = `Illuminate\Support\Facades\Facade`
	symfonySubscriber     = `Symfony\Component\EventDispatcher\EventSubscriberInterface`
	symfonyConsoleCommand = `Symfony\Component\Console\Command\Command`
	laravelConsoleCommand = `Illuminate\Console\Command`
	psrMiddleware         = `Psr\Http\Server\MiddlewareInterface`
	messengerMiddleware   = `Symfony\Component\Messenger\Middleware\MiddlewareInterface`
	messengerHandler      = `Symfony\Component\Messenger\Handler\MessageHandlerInterface`
	laravelShouldQueue    = `Illuminate\Contracts\Queue\ShouldQueue`
)

// laravelSkeletonMiddleware are the middleware classes every Laravel project got from its skeleton.
var laravelSkeletonMiddleware = map[string]bool{
	"authenticate": true, "encryptcookies": true, "preventrequestsduringmaintenance": true,
	"redirectifauthenticated": true, "trimstrings": true, "trusthosts": true, "trustproxies": true,
	"validatesignature": true, "verifycsrftoken": true,
}

var rules = []rule{
	{name: "Repository pattern", least: 2, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return hasSuffixFold(class.Name, "Repository", "RepositoryInterface") ||
				code.isA(class, doctrineRepository, doctrineEntityRepo)
		})
	}},
	{name: "Factory pattern", least: 2, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return hasSuffixFold(class.Name, "Factory", "FactoryInterface") && !code.isA(class, eloquentFactory) &&
				class.hasMethodPrefix("create", "make", "build", "for", "new", "get")
		})
	}},
	{name: "Abstract Factory", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return (class.Kind == "interface" || class.Abstract) && hasSuffixFold(class.Name, "Factory", "FactoryInterface") &&
				len(code.children[strings.ToLower(class.FQN)]) >= 2
		})
	}},
	{name: "Builder pattern", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return class.isClass() && hasSuffixFold(class.Name, "Builder") && class.ReturnsThis >= 2 &&
				(class.method("build") != nil || class.method("getResult") != nil || class.method("create") != nil)
		})
	}},
	{name: "Strategy pattern", least: 1, unit: "interface", match: strategies},
	{name: "Decorator pattern", least: 1, match: decorators},
	{name: "Observer pattern", least: 2, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return class.isClass() && (code.isA(class, symfonySubscriber) || class.hasAttribute("AsEventListener") ||
				hasSuffixFold(class.Name, "Observer", "Listener", "Subscriber"))
		})
	}},
	{name: "Command pattern", least: 2, match: func(code *model) []*phpClass {
		commands := code.selectClasses(func(class *phpClass) bool {
			return class.isClass() && hasSuffixFold(class.Name, "Command") &&
				!code.isA(class, symfonyConsoleCommand, laravelConsoleCommand) && !class.hasAttribute("AsCommand")
		})

		if len(handlers(code)) == 0 {
			return nil
		}

		return commands
	}},
	{name: "CQRS", least: 2, match: func(code *model) []*phpClass {
		commands := code.selectClasses(func(class *phpClass) bool {
			return hasSuffixFold(class.Name, "CommandHandler", "CommandBus", "CommandBusInterface")
		})
		queries := code.selectClasses(func(class *phpClass) bool {
			return hasSuffixFold(class.Name, "QueryHandler", "QueryBus", "QueryBusInterface")
		})

		if len(commands) > 0 && len(queries) > 0 {
			return append(commands, queries...)
		}

		if configHas(code, `(?m)^\s*(command|query)\.bus\s*:`) {
			return append(commands, queries...)
		}

		return nil
	}},
	{name: "Middleware pattern", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			if !class.isClass() {
				return false
			}

			if code.isA(class, psrMiddleware, messengerMiddleware) {
				return true
			}

			// Laravel: handle($request, Closure $next) in a Middleware folder, not the skeleton's.
			handle := class.method("handle")

			return handle != nil && class.inSegment("Middleware") && !laravelSkeletonMiddleware[strings.ToLower(class.Name)] &&
				takesClosure(handle.Parameters)
		})
	}},
	{name: "Pipeline pattern", least: 1, match: func(code *model) []*phpClass {
		pipelines := code.selectClasses(func(class *phpClass) bool {
			return hasSuffixFold(class.Name, "Pipeline", "PipelineInterface")
		})

		for _, base := range code.classes {
			if (base.Kind == "interface" || base.Abstract) && hasSuffixFold(trimInterface(base.Name), "Stage", "Step", "Pipe", "Processor") {
				if stages := code.children[strings.ToLower(base.FQN)]; len(stages) >= 3 {
					pipelines = append(pipelines, base)
				}
			}
		}

		return pipelines
	}},
	{name: "Chain of Responsibility", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return class.method("setNext") != nil || class.method("setSuccessor") != nil
		})
	}},
	{name: "Specification pattern", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return class.method("isSatisfiedBy") != nil
		})
	}},
	{name: "Visitor", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			visits := 0

			for _, method := range class.Methods {
				if strings.HasPrefix(method.Name, "visit") && len(method.Name) > 5 {
					visits++
				}
			}

			return visits >= 2 && (class.Kind == "interface" || class.Abstract || hasSuffixFold(class.Name, "Visitor"))
		})
	}},
	{name: "Singleton", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			instance := class.method("getInstance")

			return class.isClass() && instance != nil && instance.Static && privateConstructor.MatchString(class.Body)
		})
	}},
	{name: "Null Object", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return class.isClass() && hasPrefixFold(class.Name, "Null") && len(class.Name) > 4 &&
				class.Name[4] >= 'A' && class.Name[4] <= 'Z' && len(class.Implements)+len(class.Extends) > 0
		})
	}},
	{name: "Adapter pattern", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return class.isClass() && hasSuffixFold(class.Name, "Adapter") && len(class.Implements)+len(class.Extends) > 0
		})
	}},
	{name: "Proxy pattern", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return class.isClass() && hasSuffixFold(class.Name, "Proxy") && len(class.Implements)+len(class.Extends) > 0
		})
	}},
	{name: "Facade", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return class.isClass() && (code.isA(class, laravelFacade) || hasSuffixFold(class.Name, "Facade"))
		})
	}},
	{name: "Template Method", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			if !class.isClass() || !class.Abstract || len(code.children[strings.ToLower(class.FQN)]) < 2 {
				return false
			}

			abstract, concrete := 0, 0

			for _, method := range class.Methods {
				if method.Abstract {
					abstract++
				} else if method.Name != "__construct" {
					concrete++
				}
			}

			return abstract >= 1 && concrete >= 1
		})
	}},
	{name: "State pattern", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return (class.Kind == "interface" || class.Abstract) && hasSuffixFold(trimInterface(class.Name), "State") &&
				len(code.children[strings.ToLower(class.FQN)]) >= 3
		})
	}},
	{name: "Value Object", least: 2, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return class.isClass() && (class.inSegment("ValueObject", "ValueObjects", "VO") || hasSuffixFold(class.Name, "ValueObject"))
		})
	}},
	{name: "Data Transfer Object", least: 2, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return class.isClass() && (class.inSegment("Dto", "Dtos", "DataTransferObject", "DataTransferObjects") ||
				hasSuffixFold(class.Name, "Dto", "DataTransferObject"))
		})
	}},
	{name: "Immutability", least: 5, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool { return class.isClass() && class.Readonly })
	}},
	{name: "Fluent interface", least: 3, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool { return class.isClass() && class.ReturnsThis >= 4 })
	}},
	{name: "Service Layer", least: 5, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return class.isClass() && hasSuffixFold(class.Name, "Service") && class.inSegment("Service", "Services")
		})
	}},
	{name: "Hexagonal Architecture", least: 2, match: func(code *model) []*phpClass {
		ports := code.selectClasses(func(class *phpClass) bool { return class.inSegment("Port", "Ports") })
		adapters := code.selectClasses(func(class *phpClass) bool { return class.inSegment("Adapter", "Adapters") })

		if len(ports) == 0 || len(adapters) == 0 {
			return nil
		}

		return append(ports, adapters...)
	}},
	{name: "Clean Architecture", least: 3, match: cleanArchitecture},
	{name: "Domain-Driven Design", least: 3, match: func(code *model) []*phpClass {
		domain := code.selectClasses(func(class *phpClass) bool { return class.inSegment("Domain") })
		building := code.selectClasses(func(class *phpClass) bool {
			return class.inSegment("Domain") && (class.inSegment("ValueObject", "ValueObjects", "Aggregate", "Aggregates", "Entity", "Entities", "Event", "Events") ||
				hasSuffixFold(class.Name, "Aggregate", "AggregateRoot", "RepositoryInterface"))
		})

		if len(building) == 0 {
			return nil
		}

		return domain
	}},
	{name: "Bounded context", least: 2, unit: "context", match: boundedContexts},
	{name: "Domain events", least: 2, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return class.isClass() && class.inSegment("Domain") && (class.inSegment("Event", "Events") || hasSuffixFold(class.Name, "Event"))
		})
	}},
	{name: "Aggregates", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			// An "Aggregate" folder elsewhere may only sum up data.
			return hasSuffixFold(class.Name, "AggregateRoot") || containsAny(class.Extends, "AggregateRoot") ||
				class.inSegment("Domain") && (hasSuffixFold(class.Name, "Aggregate") || class.inSegment("Aggregate", "Aggregates"))
		})
	}},
	{name: "Event Sourcing", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			applies := 0

			for _, method := range class.Methods {
				if strings.HasPrefix(method.Name, "apply") && len(method.Name) > 5 && method.Name[5] >= 'A' && method.Name[5] <= 'Z' {
					applies++
				}
			}

			return applies >= 2 && (containsAny(class.Extends, "AggregateRoot") || hasSuffixFold(class.Name, "Aggregate", "AggregateRoot") ||
				class.method("recordThat") != nil)
		})
	}},
	{name: "Anti-corruption layer", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return class.inSegment("AntiCorruption", "AntiCorruptionLayer", "Acl") || hasSuffixFold(class.Name, "Translator") && class.inSegment("Infrastructure")
		})
	}},
	{name: "Circuit breaker", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool { return containsFold(class.Name, "CircuitBreaker") })
	}},
	{name: "Transactional outbox", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool { return containsFold(class.Name, "Outbox") || class.inSegment("Outbox") })
	}},
	{name: "Health checks", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool { return containsFold(class.Name, "HealthCheck") })
	}},
	{name: "Idempotency", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool { return containsFold(class.Name, "Idempoten") })
	}},
	{name: "Interceptor pattern", least: 1, match: func(code *model) []*phpClass {
		return code.selectClasses(func(class *phpClass) bool {
			return class.isClass() && hasSuffixFold(class.Name, "Interceptor") && len(class.Implements)+len(class.Extends) > 0
		})
	}},
	{name: "Retry pattern", least: 1, match: func(code *model) []*phpClass {
		matched := code.selectClasses(func(class *phpClass) bool {
			return containsFold(class.Name, "Retry") && class.isClass() ||
				class.isClass() && code.isA(class, laravelShouldQueue) && laravelRetry.MatchString(class.Body)
		})

		return append(matched, configClasses(code, `(?m)^\s*retry_strategy\s*:`)...)
	}},
	{name: "Dead letter queue", least: 1, match: func(code *model) []*phpClass {
		return configClasses(code, `(?m)^\s*failure_transport\s*:|dead[_-]?letter|deadLetter`)
	}},
	{name: "Event-driven", least: 5, match: func(code *model) []*phpClass {
		return handlers(code)
	}},
	{name: "Modular monolith", least: 3, unit: "module", match: modules},
}

var (
	privateConstructor = regexp.MustCompile(`(private|protected)\s+function\s+__construct\b`)
	laravelRetry       = regexp.MustCompile(`(public\s+(int\s+)?\$(tries|backoff|maxExceptions)\b|function\s+(backoff|retryUntil)\s*\()`)
)

// handlers are the project's message and job handlers (Symfony Messenger, Laravel queued jobs and listeners).
func handlers(code *model) []*phpClass {
	return code.selectClasses(func(class *phpClass) bool {
		return class.isClass() && (class.hasAttribute("AsMessageHandler") || code.isA(class, messengerHandler) ||
			code.isA(class, laravelShouldQueue) || hasSuffixFold(class.Name, "Handler") && class.method("__invoke") != nil)
	})
}

// strategies are the project's interfaces with at least three implementations of its own which other code is given (a
// constructor or method parameter of its type, or a tagged iterator), or two for an interface named so.
func strategies(code *model) []*phpClass {
	used := map[string]bool{}

	for _, class := range code.classes {
		for _, method := range class.Methods {
			for _, typeName := range method.Parameters {
				used[strings.ToLower(typeName)] = true
			}
		}
	}

	var result []*phpClass

	for _, base := range code.classes {
		if base.Kind != "interface" {
			continue
		}

		key := strings.ToLower(base.FQN)
		implementations := code.children[key]

		if hasSuffixFold(trimInterface(base.Name), "Strategy", "Policy") && len(implementations) >= 2 ||
			len(implementations) >= 3 && (used[key] || iteratorTagged(base.Body+strings.Join(base.Attributes, " "))) {
			result = append(result, base)
		}
	}

	return result
}

func iteratorTagged(text string) bool {
	return strings.Contains(text, "AutoconfigureTag") || strings.Contains(text, "TaggedIterator") || strings.Contains(text, "AutowireIterator")
}

// decorators: a class that is a T and takes a T in its constructor (Symfony's #[AsDecorator] too).
func decorators(code *model) []*phpClass {
	return code.selectClasses(func(class *phpClass) bool {
		if !class.isClass() {
			return false
		}

		if class.hasAttribute("AsDecorator") {
			return true
		}

		for _, parent := range append(append([]string{}, class.Extends...), class.Implements...) {
			if containsType(class.ConstructorTypes, parent) {
				return true
			}
		}

		return false
	})
}

// cleanArchitecture: Domain, Application and Infrastructure layers, the domain importing neither the infrastructure
// nor a framework.
func cleanArchitecture(code *model) []*phpClass {
	layers := map[string]int{}
	var domain []*phpClass

	for _, class := range code.classes {
		switch {
		case class.inSegment("Domain"):
			layers["domain"]++
			domain = append(domain, class)
		case class.inSegment("Application", "UseCase", "UseCases"):
			layers["application"]++
		case class.inSegment("Infrastructure"):
			layers["infrastructure"]++
		}
	}

	if layers["domain"] == 0 || layers["application"] == 0 || layers["infrastructure"] == 0 {
		return nil
	}

	frameworks := []string{"Symfony\\", "Illuminate\\", "Laravel\\", "Shopware\\", "Doctrine\\ORM\\", "Doctrine\\DBAL\\"}

	for _, class := range domain {
		for _, imported := range class.Imports {
			if strings.Contains(imported, "\\Infrastructure\\") || hasPrefixFold(imported, frameworks...) {
				return nil
			}
		}
	}

	return domain
}

// boundedContexts: top namespaces that each hold their own Domain layer ("Billing\Domain", "Shipping\Domain").
func boundedContexts(code *model) []*phpClass {
	contexts := map[string]*phpClass{}

	for _, class := range code.classes {
		parts := strings.Split(class.Namespace, "\\")

		for index, part := range parts {
			if strings.EqualFold(part, "Domain") && index > 0 {
				context := strings.ToLower(strings.Join(parts[:index], "\\"))

				if _, ok := contexts[context]; !ok {
					contexts[context] = class
				}
			}
		}
	}

	var result []*phpClass

	for _, class := range contexts {
		result = append(result, class)
	}

	return result
}

// modules: a Modules folder of the project's own holding several modules with their own classes.
func modules(code *model) []*phpClass {
	found := map[string]*phpClass{}

	for _, class := range code.classes {
		parts := strings.Split(class.Namespace, "\\")

		for index, part := range parts {
			if (part == "Modules" || part == "Module") && index+1 < len(parts) {
				key := strings.ToLower(strings.Join(parts[:index+2], "\\"))

				if _, ok := found[key]; !ok {
					found[key] = class
				}
			}
		}
	}

	var result []*phpClass

	for _, class := range found {
		result = append(result, class)
	}

	return result
}

// configHas reports whether a configuration file matches the expression.
func configHas(code *model, expression string) bool {
	return len(configClasses(code, expression)) > 0
}

// configClasses stands for the configuration files matching the expression as classes, so findings name them.
func configClasses(code *model, expression string) []*phpClass {
	pattern := regexp.MustCompile(expression)
	var result []*phpClass

	for _, config := range code.configs {
		if pattern.MatchString(config.Source) {
			result = append(result, &phpClass{File: config.File, Kind: "config"})
		}
	}

	return result
}

// takesClosure reports whether a parameter is a Closure (also when the file did not import it).
func takesClosure(types []string) bool {
	for _, typeName := range types {
		if lastPart(typeName) == "Closure" {
			return true
		}
	}

	return false
}

func trimInterface(name string) string {
	return strings.TrimSuffix(strings.TrimSuffix(name, "Interface"), "Contract")
}

func containsAny(names []string, part string) bool {
	for _, name := range names {
		if strings.Contains(name, part) {
			return true
		}
	}

	return false
}
