use std::{env, error::Error, io, process};
use xsd_schema::{
    validation::{
        drive_quick_xml, DriveError, SchemaValidator, ValidationError, ValidationFlags,
        ValidationSink, ValidationWarning,
    },
    xml::ParseLimits,
    SchemaSetBuilder,
};

struct Problems<'a>(&'a mut Vec<String>);

impl ValidationSink for Problems<'_> {
    fn on_error(&mut self, error: ValidationError) {
        if self.0.len() < 200 {
            self.0.push(error.to_string());
        }
    }

    fn on_warning(&mut self, _: ValidationWarning) {}
}

fn run() -> Result<(), Box<dyn Error>> {
    let mut args = env::args().skip(1);
    let mode = args.next().ok_or("missing mode")?;
    let path = args.next().ok_or("missing schema path")?;
    let compiled = SchemaSetBuilder::xsd11().add("", &path)?.compile()?;
    if let Some(failure) = compiled.directive_failures().first() {
        return Err(format!("unresolved schema location: {failure:?}").into());
    }
    if mode == "compile" {
        return Ok(());
    }

    let schema = compiled.schema_set();
    let validator = SchemaValidator::new(schema, ValidationFlags::PROCESS_ASSERTIONS);
    let mut errors = Vec::new();
    let mut runtime = validator.start_run(Problems(&mut errors));
    runtime.set_parse_limits(ParseLimits::none().with_max_depth(256));
    let result = drive_quick_xml(io::stdin().lock(), &mut runtime, schema);
    drop(runtime);
    let problems = match result {
        Ok(_) => errors,
        Err(err @ DriveError::NotWellFormed(_)) => vec![err.to_string()],
        Err(err) => return Err(err.into()),
    };
    serde_json::to_writer(io::stdout().lock(), &problems)?;
    Ok(())
}

fn main() {
    if let Err(err) = run() {
        eprintln!("{err}");
        process::exit(1);
    }
}
