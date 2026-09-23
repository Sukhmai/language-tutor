package trivia

import (
	"fmt"
	"strings"
)

const CatalogVersion = "es-survival-2026-09-23"

// Question is the immutable payload stored on each run item. Generated and
// fallback questions use exactly the same shape, so play never depends on a
// model call and old runs remain stable when content changes.
type Question struct {
	ID          string   `json:"id"`
	Lemma       string   `json:"lemma"`
	POS         string   `json:"pos"`
	Band        string   `json:"band"`
	AnswerES    string   `json:"answer_es"`
	AnswerEN    string   `json:"answer_en"`
	Explanation string   `json:"explanation"`
	Aliases     []string `json:"aliases"`
	Clues       []string `json:"clues"`
	ExampleES   string   `json:"example_es"`
	ExampleEN   string   `json:"example_en"`
	UsageNote   string   `json:"usage_note"`
}

type Catalog struct {
	Version, Language string
	Questions         []Question
}

// fallbackRows is deliberately plain data, reviewed as vocabulary content
// rather than general knowledge. Columns: lemma|POS|band|English|indirect
// clue|concrete clue|example|example translation|usage note|variants.
const fallbackRows = `
casa|NOUN|warmup|house|Puede ser un lugar de pertenencia y descanso.|Es un edificio donde vive una persona o familia.|Mi casa tiene una cocina pequeña.|My house has a small kitchen.|estar en casa|
comer|VERB|warmup|to eat|Suele ocurrir varias veces al día.|Es la acción de tomar alimentos.|Comemos juntos los domingos.|We eat together on Sundays.|comer bien|
beber|VERB|warmup|to drink|Ayuda a calmar la sed.|Es tomar un líquido por la boca.|Bebo agua después de correr.|I drink water after running.|beber agua|
libro|NOUN|warmup|book|Puede transportar a otra época sin moverse.|Tiene páginas unidas y contiene una obra escrita.|Este libro cuenta una historia breve.|This book tells a short story.|leer un libro|
grande|ADJ|warmup|big|Describe algo que supera una medida habitual.|Es lo contrario de pequeño.|Necesitamos una mesa grande.|We need a big table.|a lo grande|
pequeño|ADJ|warmup|small|Describe algo de tamaño reducido.|Es lo contrario de grande.|Vive en un pueblo pequeño.|She lives in a small town.|más pequeño|
rápido|ADJ|warmup|fast|Describe lo que tarda poco tiempo.|Es lo contrario de lento.|El tren es muy rápido.|The train is very fast.|ir rápido|
feliz|ADJ|warmup|happy|Describe un estado emocional agradable.|Una persona así siente alegría.|Estoy feliz con la noticia.|I am happy with the news.|hacer feliz|
trabajar|VERB|warmup|to work|Puede hacerse por un sueldo o una meta.|Es realizar una actividad que exige esfuerzo.|Trabajo desde casa los viernes.|I work from home on Fridays.|trabajar duro|
amigo|NOUN|warmup|friend|Es alguien elegido, no un parentesco.|Es una persona con quien existe afecto y confianza.|Mi amigo me llamó ayer.|My friend called me yesterday.|buen amigo|amiga
tiempo|NOUN|warmup|time|Se mide, se pierde y a veces parece volar.|Permite ordenar la duración y los acontecimientos.|No tengo tiempo esta mañana.|I do not have time this morning.|a tiempo|
camino|NOUN|warmup|path|Puede ser literal o una manera de alcanzar una meta.|Es una vía por donde se puede avanzar.|Seguimos el camino hasta el río.|We follow the path to the river.|en el camino|
mirar|VERB|warmup|to look|Implica dirigir la atención con los ojos.|Es observar algo voluntariamente.|Mira las nubes sobre la ciudad.|Look at the clouds over the city.|mirar de cerca|
hablar|VERB|warmup|to speak|Permite compartir ideas con la voz.|Es expresarse usando palabras.|Hablamos español en clase.|We speak Spanish in class.|hablar claro|
mañana|NOUN|warmup|morning|Llega después de la noche.|Es la primera parte del día.|La mañana está tranquila.|The morning is peaceful.|por la mañana|
familia|NOUN|warmup|family|Sus miembros pueden unirse por parentesco o elección.|Es un grupo de personas con vínculos cercanos.|Mi familia vive lejos.|My family lives far away.|en familia|
aprender|VERB|warmup|to learn|Cambia lo que una persona sabe o puede hacer.|Es adquirir conocimiento o una habilidad.|Aprendo palabras con ejemplos.|I learn words with examples.|aprender de memoria|
buscar|VERB|warmup|to look for|Comienza cuando algo no está a la vista.|Es intentar encontrar a alguien o algo.|Busco mis llaves en la mochila.|I look for my keys in the backpack.|buscar trabajo|
comprar|VERB|warmup|to buy|Normalmente implica dinero y una elección.|Es obtener algo a cambio de un precio.|Compramos fruta en el mercado.|We buy fruit at the market.|comprar en línea|
ciudad|NOUN|warmup|city|Concentra viviendas, calles y servicios.|Es una población grande y organizada.|La ciudad cambia por la noche.|The city changes at night.|centro de la ciudad|
lograr|VERB|frontier|to achieve|Suele llegar después de esfuerzo o constancia.|Es conseguir el resultado que se buscaba.|Logramos terminar antes de las seis.|We managed to finish before six.|lograr una meta|
evitar|VERB|frontier|to avoid|Actúa antes de que ocurra algo no deseado.|Es impedir o apartarse de una situación.|Evito el tráfico tomando el metro.|I avoid traffic by taking the subway.|evitar un problema|
elegir|VERB|frontier|to choose|Exige comparar posibilidades.|Es seleccionar una opción entre varias.|Elijo la ruta más corta.|I choose the shortest route.|elegir entre|
mejorar|VERB|frontier|to improve|Describe un cambio en dirección positiva.|Es producir un resultado más favorable.|La práctica mejora mi pronunciación.|Practice improves my pronunciation.|mejorar poco a poco|
recordar|VERB|frontier|to remember|Trae algo del pasado a la mente.|Es conservar o recuperar una información en la memoria.|Recuerdo su primera visita.|I remember her first visit.|recordar que|
olvidar|VERB|frontier|to forget|Puede afectar una cita, un nombre o una tarea.|Es dejar de tener algo en la memoria.|Olvidé cerrar la ventana.|I forgot to close the window.|olvidarse de|olvidarse
alcanzar|VERB|frontier|to reach|Puede referirse a una distancia o a una meta.|Es llegar hasta un punto o conseguir un nivel.|Alcanzamos la cima al mediodía.|We reached the summit at noon.|alcanzar un acuerdo|
crecer|VERB|frontier|to grow|Puede describir seres vivos, cifras o capacidades.|Es aumentar de tamaño, cantidad o importancia.|Los niños crecen muy rápido.|Children grow very fast.|hacer crecer|
compartir|VERB|frontier|to share|Convierte algo propio en algo común.|Es dar una parte o usar algo con otros.|Compartimos una mesa junto a la ventana.|We share a table by the window.|compartir con|
entender|VERB|frontier|to understand|Ocurre cuando una idea deja de resultar confusa.|Es captar el sentido de algo.|Ahora entiendo la pregunta.|Now I understand the question.|dar a entender|
acuerdo|NOUN|frontier|agreement|Puede cerrar una negociación o resolver una diferencia.|Es una decisión aceptada por varias partes.|Llegaron a un acuerdo ayer.|They reached an agreement yesterday.|de acuerdo|
entorno|NOUN|frontier|environment|Influye en una persona aunque no sea el centro.|Es el conjunto de condiciones que rodean algo.|El entorno de trabajo es tranquilo.|The work environment is calm.|en este entorno|
huella|NOUN|frontier|trace|Puede quedar en el suelo o en la memoria.|Es una marca producida por el paso o contacto.|La lluvia borró la huella.|The rain erased the footprint.|dejar huella|
logro|NOUN|frontier|achievement|Representa un resultado valioso ya conseguido.|Es el éxito obtenido tras un esfuerzo.|Terminar el curso fue un logro personal.|Finishing the course was a personal achievement.|gran logro|
pendiente|ADJ|frontier|pending|Describe algo que todavía requiere atención.|Aún no está resuelto o terminado.|La decisión sigue pendiente.|The decision is still pending.|estar pendiente de|
ajeno|ADJ|frontier|someone else's|Marca distancia respecto de la propiedad o experiencia propia.|Pertenece o corresponde a otra persona.|No debes leer el correo ajeno.|You should not read someone else's mail.|ser ajeno a|
amplio|ADJ|frontier|broad|Puede describir un espacio o un alcance considerable.|Tiene más extensión de la normal.|El informe ofrece una visión amplia.|The report offers a broad view.|en sentido amplio|
apenas|ADV|frontier|hardly|Reduce una afirmación casi hasta cero.|Indica una cantidad o grado muy pequeño.|Apenas queda café.|There is hardly any coffee left.|apenas si|
quizá|ADV|frontier|perhaps|Introduce una posibilidad sin asegurarla.|Expresa duda sobre lo que ocurrirá.|Quizá lleguemos temprano.|Perhaps we will arrive early.|quizá sea|
además|ADV|frontier|besides|Añade información a lo ya dicho.|Sirve para incorporar otro argumento o hecho.|Además, el museo es gratuito.|Besides, the museum is free.|además de|
averiguar|VERB|stretch|to find out|Termina con una información antes desconocida.|Es hacer lo necesario para descubrir la verdad de algo.|Averiguamos cuándo sale el tren.|We found out when the train leaves.|averiguar si|
plantear|VERB|stretch|to raise|Puede aplicarse a una pregunta, problema o estrategia.|Es presentar un asunto para examinarlo.|La autora plantea una duda importante.|The author raises an important question.|plantear un problema|
desempeñar|VERB|stretch|to perform|Suele acompañar funciones, cargos o papeles.|Es ejercer una responsabilidad o realizar una función.|Desempeña un papel clave en el equipo.|She plays a key role on the team.|desempeñar un papel|
abarcar|VERB|stretch|to encompass|Une varios elementos bajo un mismo alcance.|Es incluir o extenderse sobre distintas partes.|El estudio abarca tres décadas.|The study covers three decades.|abarcar desde|
carecer|VERB|stretch|to lack|Se construye normalmente con una preposición.|Es no tener algo que se considera necesario.|El cuarto carece de ventanas.|The room lacks windows.|carecer de|
afrontar|VERB|stretch|to face|Exige actuar ante algo difícil.|Es hacer frente a un problema o riesgo.|El barrio afronta nuevos retos.|The neighborhood faces new challenges.|afrontar una crisis|
respaldar|VERB|stretch|to support|Puede dar fuerza a una persona o a una afirmación.|Es prestar apoyo o aportar pruebas.|Los datos respaldan la conclusión.|The data support the conclusion.|respaldar una propuesta|
desvelar|VERB|stretch|to reveal|Hace visible lo que estaba oculto.|Es descubrir o comunicar un secreto.|El informe desvela un cambio inesperado.|The report reveals an unexpected change.|desvelar un misterio|
matiz|NOUN|stretch|nuance|Una pequeña diferencia puede cambiar toda una interpretación.|Es un rasgo sutil de significado, color o tono.|La palabra tiene un matiz irónico.|The word has an ironic nuance.|con matices|
hallazgo|NOUN|stretch|finding|Es el resultado de encontrar algo relevante.|Puede ser un descubrimiento científico o casual.|El hallazgo cambió la investigación.|The finding changed the investigation.|hallazgo importante|
reto|NOUN|stretch|challenge|Pone a prueba una capacidad sin ser necesariamente negativo.|Es una dificultad que invita a superarse.|Hablar en público fue un reto.|Speaking in public was a challenge.|aceptar el reto|
sesgo|NOUN|stretch|bias|Inclina una interpretación de manera sistemática.|Es una tendencia que altera la objetividad.|La muestra introduce un sesgo evidente.|The sample introduces an obvious bias.|sesgo de selección|
ámbito|NOUN|stretch|scope|Delimita el espacio conceptual de una actividad.|Es el campo dentro del cual algo tiene efecto.|La norma se aplica en el ámbito laboral.|The rule applies in the workplace.|en el ámbito de|
enfoque|NOUN|stretch|approach|Orienta la forma de observar o resolver algo.|Es una perspectiva o método elegido.|Necesitamos un enfoque más práctico.|We need a more practical approach.|cambiar de enfoque|
desenlace|NOUN|stretch|outcome|Llega al final de una cadena de hechos.|Es la resolución final de una historia o situación.|Nadie esperaba ese desenlace.|Nobody expected that outcome.|desenlace inesperado|
contundente|ADJ|stretch|forceful|Describe algo que deja poco espacio para la duda.|Es claro, decisivo y convincente.|Presentó una prueba contundente.|She presented compelling evidence.|respuesta contundente|
paulatino|ADJ|stretch|gradual|No sucede de golpe.|Ocurre poco a poco y de forma continua.|El cambio fue paulatino.|The change was gradual.|proceso paulatino|paulatina
vigente|ADJ|stretch|in force|Se usa para normas, acuerdos o costumbres actuales.|Todavía tiene validez o está en uso.|La ley sigue vigente.|The law remains in force.|normativa vigente|
acertado|ADJ|stretch|apt|Describe una decisión que resulta adecuada.|Es correcto o conveniente para la situación.|Fue un comentario muy acertado.|It was a very apt comment.|decisión acertada|acertada
meramente|ADV|stretch|merely|Limita algo a su sentido más básico.|Significa que algo es solo lo que se indica.|La diferencia es meramente formal.|The difference is merely formal.|meramente anecdótico|
paulatinamente|ADV|stretch|gradually|Describe un cambio sin saltos bruscos.|Significa poco a poco a lo largo del tiempo.|La situación mejoró paulatinamente.|The situation gradually improved.|avanzar paulatinamente|
sumamente|ADV|stretch|extremely|Aumenta mucho la intensidad de un adjetivo.|Equivale a decir en un grado muy alto.|La tarea resultó sumamente difícil.|The task proved extremely difficult.|sumamente útil|
asimismo|ADV|stretch|likewise|Conecta una idea nueva con otra semejante.|Sirve para añadir algo en el mismo sentido.|Asimismo, conviene revisar los datos.|Likewise, the data should be reviewed.|y asimismo|
`

func LoadCatalog() (*Catalog, error) {
	c := &Catalog{Version: CatalogVersion, Language: "es"}
	for i, line := range strings.Split(strings.TrimSpace(fallbackRows), "\n") {
		p := strings.Split(line, "|")
		if len(p) != 10 {
			return nil, fmt.Errorf("fallback row %d has %d fields", i+1, len(p))
		}
		kind := map[string]string{"NOUN": "una cosa, idea o persona", "VERB": "una acción o un cambio", "ADJ": "una cualidad", "ADV": "una circunstancia"}[p[1]]
		aliases := []string{}
		if p[9] != "" {
			aliases = strings.Split(p[9], ",")
		}
		c.Questions = append(c.Questions, Question{
			ID: fmt.Sprintf("es-fallback-%03d", i+1), Lemma: p[0], POS: p[1], Band: p[2], AnswerES: p[0], AnswerEN: p[3], Aliases: aliases,
			Clues:       []string{"Puede aparecer tanto en conversación como en textos cotidianos.", p[4], "En la oración suele expresar " + kind + ".", p[5]},
			Explanation: p[5], ExampleES: p[6], ExampleEN: p[7], UsageNote: p[8],
		})
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Catalog) Validate() error {
	if c.Language == "" || len(c.Questions) < 60 {
		return fmt.Errorf("fallback catalog requires at least 60 questions")
	}
	seen := map[string]bool{}
	for _, q := range c.Questions {
		if seen[q.ID] || q.ID == "" || len(q.Clues) != 4 || q.Lemma == "" || q.AnswerEN == "" {
			return fmt.Errorf("invalid fallback question %q", q.ID)
		}
		seen[q.ID] = true
		if q.POS != "NOUN" && q.POS != "VERB" && q.POS != "ADJ" && q.POS != "ADV" {
			return fmt.Errorf("invalid POS for %s", q.ID)
		}
		for _, clue := range q.Clues {
			if ContainsAnswer(clue, q.AnswerES, q.Aliases) {
				return fmt.Errorf("answer leak in %s", q.ID)
			}
		}
	}
	return nil
}

func (c *Catalog) ForBand(band string) []Question {
	var out []Question
	for _, q := range c.Questions {
		if q.Band == band {
			out = append(out, q)
		}
	}
	return out
}
